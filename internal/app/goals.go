package app

import (
	"encoding/csv"
	"errors"
	"fmt"
	"html/template"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/babyagi-alternative-source-code/internal/platform"
)

// board is the list of a goal as it is right now.
type board struct {
	Tasks  []Row
	By     map[int64]Row
	Needs  map[int64][]int64
	Ranked []Ranked
}

func itemOf(t Row, needs []int64) Item {
	return Item{ID: t.I("id"), N: t.I("n"), Value: t.I("value"), Effort: t.I("effort"), Due: t.S("due"), Status: t.S("status"), Needs: needs, Place: t.I("place"), PlacedAt: t.I("placed_at")}
}

func needsOf(db reader, goal int64) (map[int64][]int64, error) {
	ns, err := db.All("SELECT n.task_id,n.need_id FROM needs n JOIN tasks t ON t.id=n.task_id WHERE t.goal_id=? ORDER BY n.need_id", goal)
	m := map[int64][]int64{}
	for _, n := range ns {
		m[n.I("task_id")] = append(m[n.I("task_id")], n.I("need_id"))
	}
	return m, err
}

func weights(g Row) Weights {
	return Weights{g.I("w_value"), g.I("w_effort"), g.I("w_waiting"), g.I("w_date")}
}

func (s *service) board(db reader, g Row) (*board, error) {
	b := &board{By: map[int64]Row{}}
	var err error
	if b.Tasks, err = db.All("SELECT * FROM tasks WHERE goal_id=? ORDER BY n", g.I("id")); err != nil {
		return nil, err
	}
	if b.Needs, err = needsOf(db, g.I("id")); err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(b.Tasks))
	for _, t := range b.Tasks {
		b.By[t.I("id")] = t
		items = append(items, itemOf(t, b.Needs[t.I("id")]))
	}
	b.Ranked = Order(items, weights(g), dayOf(s.now(), zone(g.S("tz"))))
	return b, nil
}

// next is the first task of the list that anybody could start now.
func (b *board) next(ok func(Row) bool) Row {
	for _, r := range b.Ranked {
		if t := b.By[r.ID]; r.Status == open && !r.Blocked && (ok == nil || ok(t)) {
			return t
		}
	}
	return nil
}

func (b *board) numbers(ids []int64) string {
	out := []string{}
	for _, i := range ids {
		out = append(out, "#"+b.By[i].S("n"))
	}
	return strings.Join(out, ", ")
}

func namesOf(db reader, ws int64) map[int64]string {
	us, _ := db.All("SELECT id,name FROM users WHERE id IN (SELECT user_id FROM members WHERE workspace_id=?1) OR id IN (SELECT user_id FROM goals WHERE workspace_id=?1) OR id IN (SELECT e.user_id FROM events e JOIN goals g ON g.id=e.goal_id WHERE g.workspace_id=?1)", ws)
	m := map[int64]string{}
	for _, u := range us {
		m[u.I("id")] = u.S("name")
	}
	return m
}

// names may only be used outside a transaction: a second connection inside one could wait for ever.
func (s *service) names(ws int64) map[int64]string { return namesOf(s.a.DB, ws) }

// cause says in words where a task came from.
func cause(t Row, by map[int64]Row, names map[int64]string) string {
	from := ""
	if p := by[t.I("cause_task")]; p != nil {
		from = "#" + p.S("n")
	}
	switch {
	case t.S("cause") == "recipe":
		return "from the recipe"
	case t.S("cause") == "plan":
		return "proposed by the model for the goal"
	case from != "" && t.I("origin") == 0:
		return "proposed by the model from the result of " + from
	case from != "":
		return names[t.I("origin")] + ", because of the result of " + from
	case names[t.I("origin")] != "":
		return "added by " + names[t.I("origin")]
	}
	return "added by hand"
}

func (s *service) goalRoutes() {
	a := s.a
	a.Member("GET /app/goals", "viewer", s.goals)
	a.Member("GET /app/goals/new", "editor", func(c *ctx) error {
		g := Row{"max_open": 20, "max_depth": 4, "max_requests": 40, "model": "ask", "closing": "person", "intake": "ask", "auto_max": 2, "new_doer": "both", "check_by": "self", "stop_dry": 0, "stop_measure": 1, "w_value": 4, "w_effort": 2, "w_waiting": 3, "w_date": 3, "m_from": 0, "m_to": 0, "m_now": 0, "tz": zoneName(c.User.S("timezone"))}
		d := Row{"Title": "New goal", "G": g, "Lead": true}
		if id := (Row{"n": c.F("recipe")}).I("n"); id > 0 {
			r, err := a.Record("recipes", c.WSID(), id)
			if err != nil {
				return err
			}
			g["title"], g["outcome"], d["Recipe"] = r.S("name"), r.S("outcome"), r
		}
		return s.goalForm(c, d)
	})
	a.Member("POST /app/goals", "editor", func(c *ctx) error {
		id, err := s.create(c)
		if err != nil {
			d := Row{"Title": "New goal", "Lead": true}
			if r := (Row{"n": c.F("recipe")}).I("n"); r > 0 {
				d["Recipe"], _ = a.Record("recipes", c.WSID(), r)
			}
			return s.typed(c, Row{}, d, err)
		}
		return c.Go(fmt.Sprintf("/app/goals/%d", id), "The goal is running. Add the first tasks.")
	})
	a.Member("GET /app/goals/export.csv", "viewer", s.exportGoals)
	a.Member("GET /app/goals/{id}", "viewer", s.goal)
	a.Member("GET /app/goals/{id}/limits", "viewer", func(c *ctx) error {
		g, err := goalOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		return s.goalForm(c, Row{"Title": g.S("title"), "G": g, "Lead": leads(c, g) && !closed(g), "Tab": "limits"})
	})
	a.Member("POST /app/goals/{id}/limits", "editor", s.limits)
	a.Member("POST /app/goals/{id}/pause", "editor", func(c *ctx) error {
		return s.lead(c, "Paused. Nothing new is started. A request that is already out is kept when its answer comes, and not sent twice.", func(x *act) error {
			if !x.active() {
				return notActive
			}
			x.g["status"] = "paused"
			if err := x.Run("UPDATE goals SET status='paused',halt='' WHERE id=?", x.g.I("id")); err != nil {
				return err
			}
			if err := x.quiet(); err != nil {
				return err
			}
			return x.log(0, "paused", "", "", "")
		})
	})
	a.Member("POST /app/goals/{id}/resume", "editor", func(c *ctx) error {
		return s.lead(c, "The goal goes on.", func(x *act) error {
			if x.g.S("status") != "paused" {
				return userErr("Only a paused goal can go on.")
			}
			switch {
			case x.g.S("ends_on") != "" && x.today() > x.g.S("ends_on"):
				return userErr("The end date has passed. Set a later one under Limits first.")
			case x.g.B("stop_measure") && x.g.S("measure") != "" && reached(x.g):
				return userErr("The target is reached. End the goal, or change the target or this rule under Limits.")
			}
			if err := s.room(x.store, c, x.g.I("id")); err != nil {
				return err
			}
			x.g["status"], x.g["dry_from"] = "active", x.Int("SELECT COALESCE(MAX(done_n),0) FROM tasks WHERE goal_id=?", x.g.I("id"))
			if err := x.Run("UPDATE goals SET status='active',halt='',dry_from=? WHERE id=?", x.g["dry_from"], x.g.I("id")); err != nil {
				return err
			}
			return x.log(0, "went on", "", "", "")
		})
	})
	a.Member("POST /app/goals/{id}/end", "editor", func(c *ctx) error {
		how, why := c.F("how"), clean(c.F("verdict"), 2000)
		if how != "finished" && how != "stopped" {
			return userErr("Say whether the goal was reached or given up.")
		}
		if why == "" {
			return userErr("Write one sentence about how it ended. It is the first thing people look for later.")
		}
		return s.lead(c, "The goal has ended. Its list stays readable.", func(x *act) error {
			if closed(x.g) {
				return isClosed
			}
			if err := x.quiet(); err != nil {
				return err
			}
			x.g["status"] = how
			if err := x.Run("UPDATE goals SET status=?,halt='',verdict=?,closed_at=? WHERE id=?", how, why, s.now(), x.g.I("id")); err != nil {
				return err
			}
			if err := x.Run("UPDATE handovers SET status='ended',answered_at=? WHERE status='asked' AND task_id IN (SELECT id FROM tasks WHERE goal_id=?)", s.now(), x.g.I("id")); err != nil {
				return err
			}
			return x.log(0, map[string]string{"finished": "finished the goal", "stopped": "gave up the goal"}[how], "", "", why)
		})
	})
	a.Member("POST /app/goals/{id}/reopen", "editor", func(c *ctx) error {
		return s.lead(c, "Opened again and paused. Look at the limits, then let it go on.", func(x *act) error {
			if !closed(x.g) {
				return userErr("This goal has not ended.")
			}
			x.g["status"] = "paused"
			if err := x.Run("UPDATE goals SET status='paused',closed_at=0 WHERE id=?", x.g.I("id")); err != nil {
				return err
			}
			return x.log(0, "opened the goal again", "", "", "")
		})
	})
	a.Member("POST /app/goals/{id}/lead", "editor", func(c *ctx) error {
		to := (Row{"n": c.F("user")}).I("n")
		return s.lead(c, "The goal has a new lead.", func(x *act) error {
			if x.Int("SELECT COUNT(*) FROM members WHERE workspace_id=? AND user_id=? AND role<>'viewer'", c.WSID(), to) == 0 {
				return userErr("Choose a member who can edit.")
			}
			if err := x.Run("INSERT OR IGNORE INTO goal_people(goal_id,user_id) SELECT id,user_id FROM goals WHERE id=? AND EXISTS(SELECT 1 FROM members m WHERE m.workspace_id=goals.workspace_id AND m.user_id=goals.user_id)", x.g.I("id")); err != nil {
				return err
			}
			if err := x.Run("UPDATE goals SET user_id=? WHERE id=?", to, x.g.I("id")); err != nil {
				return err
			}
			x.notify(to, "You lead the goal “"+short(x.g.S("title"))+"” now", fmt.Sprintf("/app/goals/%d", x.g.I("id")))
			return x.log(0, "passed on the lead", "", "", "to "+namesOf(x, c.WSID())[to])
		})
	})
	a.Member("POST /app/goals/{id}/measure", "editor", func(c *ctx) error {
		v, err := number(c.F("value"))
		if err != nil {
			return err
		}
		note := line(c.F("note"), 300)
		return s.back(c, "Written down.", s.do(c, c.ID("id"), func(x *act) error {
			if closed(x.g) {
				return isClosed
			}
			if x.g.S("measure") == "" {
				return userErr("This goal has no measure. Its lead can add one under Limits.")
			}
			if _, err := x.Insert("measures", Row{"goal_id": x.g.I("id"), "user_id": c.UID(), "value": v, "note": note, "created_at": s.now()}); err != nil {
				return err
			}
			x.g["m_now"] = v
			if err := x.Run("UPDATE goals SET m_now=? WHERE id=?", v, x.g.I("id")); err != nil {
				return err
			}
			return x.log(0, "measured", "", "", strings.TrimSpace(num(v)+" "+x.g.S("measure")+". "+note))
		}))
	})
	a.Member("POST /app/goals/{id}/delete", "editor", func(c *ctx) error {
		g, err := goalOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		if !leads(c, g) {
			return platform.ErrForbidden
		}
		if !closed(g) {
			return userErr("End the goal before you delete it.")
		}
		if _, err := a.DB.Run("DELETE FROM goals WHERE id=? AND status IN ('finished','stopped')", g.I("id")); err != nil {
			return err
		}
		c.Audit("goal.delete", g.S("id"))
		return c.Go("/app/goals", "Deleted with its tasks, results and facts.")
	})
	a.Member("GET /app/goals/{id}/tree", "viewer", func(c *ctx) error {
		g, err := goalOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		es, err := a.DB.All("SELECT e.*,t.n,t.title FROM events e LEFT JOIN tasks t ON t.id=e.task_id WHERE e.goal_id=? ORDER BY e.id DESC LIMIT 200", g.I("id"))
		if err != nil {
			return err
		}
		return s.page(c, "tree", g, "tree", Row{"Events": es, "Names": s.names(c.WSID()), "Count": a.DB.Int("SELECT COUNT(*) FROM tasks WHERE goal_id=?", g.I("id"))})
	})
	a.Member("GET /app/goals/{id}/tree.json", "viewer", s.treeData)
	a.Member("GET /app/goals/{id}/requests", "viewer", func(c *ctx) error {
		g, err := goalOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		js, err := a.DB.All("SELECT j.*,t.n,t.title FROM jobs j LEFT JOIN tasks t ON t.id=j.task_id WHERE j.goal_id=? ORDER BY j.id DESC LIMIT 200", g.I("id"))
		if err != nil {
			return err
		}
		return s.page(c, "requests", g, "requests", Row{"Jobs": js, "Names": s.names(c.WSID())})
	})
	a.Member("GET /app/goals/{id}/export.csv", "viewer", s.exportCSV)
	a.Member("GET /app/goals/{id}/export.md", "viewer", s.exportText)
}

// lead runs a change that only the lead of the goal or a manager may make.
func (s *service) lead(c *ctx, msg string, fn func(*act) error) error {
	return s.back(c, msg, s.do(c, c.ID("id"), func(x *act) error {
		if !leads(c, x.g) {
			return platform.ErrForbidden
		}
		return fn(x)
	}))
}

// back returns to the page a form was sent from.
func (s *service) back(c *ctx, msg string, err error) error {
	if err != nil {
		return err
	}
	return c.Go(s.from(c), msg)
}

// from is the page a form was sent from, or the page of its goal.
func (s *service) from(c *ctx) string {
	if b := c.F("back"); strings.HasPrefix(b, "/app/") && !strings.ContainsAny(b, "\\\r\n") && !strings.Contains(b, "//") {
		return b
	}
	p := strings.Split(c.R.URL.Path, "/")
	if len(p) > 3 {
		return strings.Join(p[:4], "/")
	}
	return "/app"
}

// page renders a page of one goal.
func (s *service) page(c *ctx, name string, g Row, tab string, d Row) error {
	d["Title"], d["G"], d["Tab"], d["Leads"], d["Closed"], d["Ready"] = g.S("title"), g, tab, leads(c, g), closed(g), s.model(g.I("workspace_id")).Ready()
	d["Doubts"] = s.a.DB.Int("SELECT COUNT(*) FROM doubts WHERE goal_id=? AND status='open'", g.I("id"))
	d["Live"] = s.a.DB.Int("SELECT COUNT(*) FROM jobs WHERE goal_id=? AND status IN ('waiting','running')", g.I("id"))
	return c.Render(name, d)
}

func zoneName(s string) string {
	if zone(s) == time.UTC {
		return "UTC"
	}
	return s
}

func number(s string) (float64, error) {
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	if strings.Count(s, ",") == 1 && !strings.Contains(s, ".") {
		s = strings.Replace(s, ",", ".", 1)
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v > 1e12 || v < -1e12 || v != v {
		return 0, userErr("Enter a number, for example 12 or 12.5.")
	}
	return v, nil
}

func num(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func (s *service) goals(c *ctx) error {
	want := c.F("show")
	cond := map[string]string{"": "g.status IN ('active','paused')", "ended": "g.status IN ('finished','stopped')"}[want]
	if cond == "" {
		want, cond = "", "g.status IN ('active','paused')"
	}
	gs, err := s.a.DB.All("SELECT g.*,(SELECT COUNT(*) FROM tasks t WHERE t.goal_id=g.id AND t.status IN ('open','working','checking')) AS opens,(SELECT COUNT(*) FROM tasks t WHERE t.goal_id=g.id AND t.status='done') AS dones,(SELECT COUNT(*) FROM tasks t WHERE t.goal_id=g.id AND t.status='proposed') AS waits FROM goals g WHERE g.workspace_id=? AND "+cond+" AND "+seen+" ORDER BY g.status,g.id DESC LIMIT 300", append([]any{c.WSID()}, seenArgs(c)...)...)
	if err != nil {
		return err
	}
	for _, g := range gs {
		g["shape"] = s.shape(g, 220, 34)
	}
	return c.Render("goals", Row{"Title": "Goals", "Rows": gs, "Show": want, "Names": s.names(c.WSID())})
}

func (s *service) goalForm(c *ctx, d Row) error {
	g := d["G"].(Row)
	ms, err := s.a.DB.All("SELECT u.id,u.name,m.role FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? ORDER BY u.name", c.WSID())
	if err != nil {
		return err
	}
	in, _ := s.a.DB.All("SELECT user_id FROM goal_people WHERE goal_id=?", g.I("id"))
	for _, m := range ms {
		m["in"] = slices.ContainsFunc(in, func(r Row) bool { return r.I("user_id") == m.I("id") })
		if d["Typed"] != nil {
			m["in"] = slices.Contains(c.R.PostForm["people"], m.S("id"))
		}
	}
	d["People"], d["Ready"], d["Names"] = ms, s.model(c.WSID()).Ready(), s.names(c.WSID())
	d["Mine"] = g.I("id") == 0 || g.I("user_id") == c.UID()
	if g.I("id") > 0 {
		return s.page(c, "limits", g, "limits", d)
	}
	return c.Render("goalform", d)
}

// readGoal checks the form of a goal.
func readGoal(c *ctx, today string) (Row, error) {
	g := Row{"title": line(c.F("title"), 200), "outcome": clean(c.F("outcome"), 1000), "background": clean(c.F("background"), 6000), "measure": line(c.F("measure"), 80), "ends_on": c.F("ends_on"), "tz": c.F("tz")}
	if g.S("title") == "" || g.S("outcome") == "" {
		return nil, userErr("A goal needs a name and an outcome that people can check.")
	}
	for _, k := range []string{"m_from", "m_to"} {
		v := 0.0
		if t := c.F(k); t != "" {
			var err error
			if v, err = number(t); err != nil {
				return nil, err
			}
		}
		g[k] = v
	}
	if g.S("measure") != "" && g["m_from"] == g["m_to"] {
		return nil, userErr("Start and target of the measure must differ, otherwise nobody can see progress.")
	}
	if e := g.S("ends_on"); e != "" && !validDay(e) {
		return nil, userErr("Enter the end date as a date.")
	} else if e != "" && e < today {
		return nil, userErr("The end date is in the past.")
	}
	if _, err := time.LoadLocation(g.S("tz")); err != nil || g.S("tz") == "" || g.S("tz") == "Local" {
		return nil, userErr("The time zone is unknown. Use a name such as Europe/Berlin.")
	}
	for k, r := range map[string][2]int64{"max_open": {1, 5000}, "max_depth": {0, 20}, "max_requests": {0, 100000}, "auto_max": {0, 8}, "stop_dry": {0, 50}, "w_value": {0, 9}, "w_effort": {0, 9}, "w_waiting": {0, 9}, "w_date": {0, 9}} {
		n, err := strconv.ParseInt(c.F(k), 10, 64)
		if err != nil || n < r[0] || n > r[1] {
			return nil, userErr(fmt.Sprintf("“%s” must be a whole number from %d to %d.", limitNames[k], r[0], r[1]))
		}
		g[k] = n
	}
	if g.I("w_value")+g.I("w_effort")+g.I("w_waiting")+g.I("w_date") == 0 {
		return nil, userErr("At least one weight must be above 0, otherwise there is no order.")
	}
	for k, os := range map[string][]string{"model": {"off", "ask", "steady"}, "closing": {"person", "model"}, "intake": {"ask", "auto"}, "new_doer": {"person", "both", "model"}, "check_by": {"self", "other"}} {
		if !slices.Contains(os, c.F(k)) {
			return nil, userErr("Choose one of the listed options.")
		}
		g[k] = c.F(k)
	}
	g["stop_measure"], g["private"] = 0, 0
	if c.F("stop_measure") == "1" {
		g["stop_measure"] = 1
	}
	if c.F("private") == "1" {
		g["private"] = 1
	}
	return g, nil
}

var limitNames = map[string]string{"max_open": "Open tasks at the same time", "max_depth": "Generations", "max_requests": "Model requests", "auto_max": "New tasks per result", "stop_dry": "Results without a new task", "w_value": "Weight of value", "w_effort": "Weight of ease", "w_waiting": "Weight of waiting tasks", "w_date": "Weight of the date"}

// room fails when the plan allows no further running goal.
func (s *service) room(db reader, c *ctx, except int64) error {
	lim, ok := s.a.PlanOf(c.WS).Limits["goals"]
	if ok && lim >= 0 && db.Int("SELECT COUNT(*) FROM goals WHERE workspace_id=? AND status IN ('active','paused') AND id<>?", c.WSID(), except) >= lim {
		return userErr(fmt.Sprintf("Your plan includes %d goals that have not ended. End one or upgrade.", lim))
	}
	return nil
}

func (s *service) people(db store, c *ctx, goal int64) error {
	if err := db.Run("DELETE FROM goal_people WHERE goal_id=?", goal); err != nil {
		return err
	}
	for _, p := range c.R.PostForm["people"] {
		n, _ := strconv.ParseInt(p, 10, 64)
		if err := db.Run("INSERT OR IGNORE INTO goal_people(goal_id,user_id) SELECT ?,user_id FROM members WHERE workspace_id=? AND user_id=?", goal, c.WSID(), n); err != nil {
			return err
		}
	}
	return nil
}

// typed shows the form again with everything the person wrote when it could not be saved.
func (s *service) typed(c *ctx, g, d Row, err error) error {
	if u := platform.UserError(""); !errors.As(err, &u) {
		return err
	}
	for _, k := range []string{"title", "outcome", "background", "measure", "m_from", "m_to", "ends_on", "tz", "max_open", "max_depth", "max_requests", "auto_max", "stop_dry", "w_value", "w_effort", "w_waiting", "w_date", "model", "closing", "intake", "new_doer", "check_by"} {
		g[k] = c.F(k)
	}
	g["stop_measure"], g["private"] = (Row{"n": c.F("stop_measure")}).I("n"), (Row{"n": c.F("private")}).I("n")
	d["G"], d["Say"], d["Typed"] = g, err.Error(), true
	c.W.WriteHeader(422)
	return s.goalForm(c, d)
}

// create makes a goal from the fields of a form.
func (s *service) create(c *ctx) (int64, error) {
	g, err := readGoal(c, dayOf(s.now(), zone(c.F("tz"))))
	if err != nil {
		return 0, err
	}
	var steps []Step
	recipe := (Row{"n": c.F("recipe")}).I("n")
	if recipe > 0 {
		r, err := s.a.Record("recipes", c.WSID(), recipe)
		if err != nil {
			return 0, err
		}
		if steps, err = ReadSteps(r.S("steps")); err != nil {
			return 0, err
		}
	}
	id, plan := int64(0), steps == nil && c.F("plan") == "1" && g.S("model") != "off" && s.model(c.WSID()).Ready()
	err = s.change(c.UID(), func(db store) (Row, error) {
		if err := s.room(db, c, 0); err != nil {
			return nil, err
		}
		g["workspace_id"], g["user_id"], g["created_at"], g["m_now"], g["recipe_id"], g["status"] = c.WSID(), c.UID(), s.now(), g["m_from"], recipe, "active"
		var err error
		if id, err = db.Insert("goals", g); err != nil {
			return nil, err
		}
		if err := s.people(db, c, id); err != nil {
			return nil, err
		}
		return db.One("SELECT * FROM goals WHERE id=?", id)
	}, func(x *act) error {
		if err := x.log(0, "started the goal", "", "", g.S("outcome")); err != nil {
			return err
		}
		ids := []int64{}
		for i, st := range steps {
			status := open
			if int64(i) >= x.g.I("max_open") {
				status = proposed
			}
			t, err := x.insert(Row{"title": st.Title, "why": st.Why, "proof": st.Proof, "material": st.Material, "value": st.Value, "effort": st.Effort, "cause": "recipe", "origin": c.UID(), "status": status}, "added")
			if err != nil {
				return err
			}
			ids = append(ids, t)
		}
		for i, st := range steps {
			for _, n := range st.Needs {
				if err := x.Run("INSERT OR IGNORE INTO needs(task_id,need_id) VALUES(?,?)", ids[i], ids[n-1]); err != nil {
					return err
				}
			}
		}
		if plan {
			return x.queue("plan", nil)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	c.Audit("goal.create", strconv.FormatInt(id, 10))
	return id, nil
}

func (s *service) limits(c *ctx) error {
	id := c.ID("id")
	old, err := goalOf(s.a.DB, c, id)
	if err != nil {
		return err
	}
	if !leads(c, old) {
		return platform.ErrForbidden
	}
	today := dayOf(s.now(), zone(c.F("tz")))
	if c.F("ends_on") == old.S("ends_on") {
		today = "" // an unchanged date may already have passed
	}
	g, err := readGoal(c, today)
	if err != nil {
		return s.typed(c, old, Row{"Title": old.S("title"), "Lead": !closed(old)}, err)
	}
	rev, _ := strconv.ParseInt(c.F("rev"), 10, 64)
	return s.back(c, "Saved.", s.do(c, id, func(x *act) error {
		if closed(x.g) {
			return isClosed
		}
		if x.g.I("rev") != rev {
			return userErr("Somebody changed this goal while you were writing. Nothing was saved. Look at the new values and try again.")
		}
		if x.g.I("user_id") != c.UID() {
			g["private"] = x.g["private"] // only the lead decides who sees the goal
		} else if err := s.people(x.store, c, id); err != nil {
			return err
		}
		if g.S("measure") != x.g.S("measure") || g["m_from"] != real(x.g["m_from"]) {
			if x.Int("SELECT COUNT(*) FROM measures WHERE goal_id=?", id) == 0 {
				g["m_now"] = g["m_from"]
			}
		}
		sets, args, said := []string{"rev=rev+1"}, []any{}, []string{}
		for k, v := range g {
			sets, args = append(sets, k+"=?"), append(args, v)
			if n := limitNames[k]; n != "" && x.g.I(k) != g.I(k) {
				said = append(said, fmt.Sprintf("%s: %d instead of %d", n, g.I(k), x.g.I(k)))
			}
		}
		if err := x.Run("UPDATE goals SET "+strings.Join(sets, ",")+" WHERE id=?", append(args, id)...); err != nil {
			return err
		}
		if x.g, err = x.One("SELECT * FROM goals WHERE id=?", id); err != nil {
			return err
		}
		if x.g.S("model") == "off" {
			if err := x.quiet(); err != nil {
				return err
			}
		}
		slices.Sort(said)
		return x.log(0, "changed goal or limits", "", "", strings.Join(said, ". "))
	}))
}

// view is a task prepared for a page.
func (s *service) view(b *board, r Ranked, names map[int64]string) Row {
	t := b.By[r.ID]
	v := Row{}
	for k, x := range t {
		v[k] = x
	}
	v["r"], v["cause_say"], v["who"], v["parts"], v["score"], v["rank"], v["calculated"], v["blocked"] = r, cause(t, b.By, names), names[t.I("assignee")], r.Parts, r.Score, r.Rank, r.Calculated, r.Blocked
	v["waits_say"], v["stuck_say"], v["placer"], v["proofs"] = b.numbers(r.Waits), b.numbers(r.Stuck), names[t.I("place_by")], lines(t.S("proof"))
	v["due_say"], v["until_say"] = sayDay(t.S("due")), sayDay(t.S("until"))
	return v
}

func (s *service) goal(c *ctx) error {
	g, err := goalOf(s.a.DB, c, c.ID("id"))
	if err != nil {
		return err
	}
	b, err := s.board(s.a.DB, g)
	if err != nil {
		return err
	}
	names := s.names(c.WSID())
	q, show := c.F("q"), c.F("show")
	find := strings.ToLower(q)
	pg := max(1, (Row{"n": c.F("page")}).I("n"))
	rows, total := []Row{}, int64(0)
	const size = 60
	hit := func(t Row) bool {
		return find == "" || strings.Contains(strings.ToLower(t.S("title")+"\n"+t.S("why")), find) || "#"+t.S("n") == find
	}
	for _, r := range b.Ranked {
		t := b.By[r.ID]
		if !hit(t) || show == "mine" && t.I("assignee") != c.UID() || show == "ready" && (r.Blocked || r.Status != open) {
			continue
		}
		if total++; total > (pg-1)*size && total <= pg*size {
			rows = append(rows, s.view(b, r, names))
		}
	}
	asks, later, ended := []Row{}, []Row{}, []Row{}
	doneN := int64(0)
	for _, t := range b.Tasks {
		t["cause_say"], t["who"] = cause(t, b.By, names), names[t.I("assignee")]
		switch t.S("status") {
		case proposed:
			if tw := b.By[t.I("twin")]; tw != nil {
				t["twin_n"], t["twin_title"], t["twin_status"] = tw.I("n"), tw.S("title"), tw.S("status")
			}
			t["proofs"] = lines(t.S("proof"))
			asks = append(asks, t)
		case postponed:
			t["until_say"] = sayDay(t.S("until"))
			later = append(later, t)
		case done:
			doneN++
			ended = append(ended, t)
		case dropped, declined, merged:
			ended = append(ended, t)
		}
	}
	slices.SortFunc(ended, func(x, y Row) int { return int(y.I("touched_at") - x.I("touched_at")) })
	many := len(ended)
	ended = ended[:min(len(ended), 12)]
	fc := s.forecast(g, int64(len(b.Ranked)))
	d := Row{"Rows": rows, "Total": total, "Page": pg, "Prev": pg - 1, "NextPage": pg + 1, "More": total > pg*size, "Q": q, "Show": show, "Asks": asks, "Later": later, "Ended": ended, "EndedMany": many, "Done": doneN, "Open": int64(len(b.Ranked)), "Names": names,
		"Shape": s.shape(g, 640, 120), "Forecast": fc, "Next": b.next(nil), "Percent": progress(g)}
	if fc.From != "" {
		d["From"], d["To"] = sayDay(fc.From), sayDay(fc.To)
	}
	d["Ends"], d["Late"] = sayDay(g.S("ends_on")), g.S("ends_on") != "" && fc.To > g.S("ends_on")
	return s.page(c, "goal", g, "list", d)
}

func progress(g Row) int64 {
	from, to, now := real(g["m_from"]), real(g["m_to"]), real(g["m_now"])
	if g.S("measure") == "" || from == to {
		return -1
	}
	return clamp(int64(100*(now-from)/(to-from)), 0, 100)
}

// steps returns the number of open tasks after every change, with its moment.
func (s *service) steps(goal int64) (at, size []int64) {
	es, _ := s.a.DB.All("SELECT was,now,created_at FROM events WHERE goal_id=? AND now<>'' ORDER BY id", goal)
	n := int64(0)
	for _, e := range es {
		d := int64(0)
		if isOpen(e.S("now")) {
			d++
		}
		if isOpen(e.S("was")) {
			d--
		}
		if d != 0 {
			n += d
			at, size = append(at, e.I("created_at")), append(size, n)
		}
	}
	return at, size
}

// shape draws how the list grew and shrank.
func (s *service) shape(g Row, w, h int) template.HTML {
	at, size := s.steps(g.I("id"))
	if len(at) < 2 {
		return ""
	}
	end := s.now()
	if g.I("closed_at") > 0 {
		end = g.I("closed_at")
	}
	from, top := g.I("created_at"), int64(1)
	end = max(end, at[len(at)-1], from+1)
	from = min(from, at[0])
	for _, n := range size {
		top = max(top, n)
	}
	x := func(t int64) float64 { return float64(t-from) / float64(end-from) * float64(w) }
	y := func(n int64) float64 { return float64(h) - 2 - float64(n)/float64(top)*float64(h-6) }
	var b strings.Builder
	fmt.Fprintf(&b, "M%.1f %d", x(from), h)
	last := int64(0)
	for i := range at {
		fmt.Fprintf(&b, "L%.1f %.1fL%.1f %.1f", x(at[i]), y(last), x(at[i]), y(size[i]))
		last = size[i]
	}
	fmt.Fprintf(&b, "L%.1f %.1fL%.1f %dZ", x(end), y(last), x(end), h)
	return template.HTML(fmt.Sprintf(`<svg class="shape" viewBox="0 0 %d %d" preserveAspectRatio="none" role="img" aria-label="Open tasks over time: at most %d, now %d"><path d="%s"/></svg>`, w, h, top, last, b.String()))
}

// forecast reads the pace of the last four weeks and looks ahead.
func (s *service) forecast(g Row, opens int64) Forecast {
	z := zone(g.S("tz"))
	today := dayOf(s.now(), z)
	if closed(g) {
		return Forecast{Say: "The goal has ended."}
	}
	first := dayOf(g.I("created_at"), z)
	start := max(first, addDays(today, -28))
	off := s.daysOff(g.I("workspace_id"))
	es, _ := s.a.DB.All("SELECT e.was,e.now,e.created_at,t.cause FROM events e JOIN tasks t ON t.id=e.task_id WHERE e.goal_id=? AND e.now<>'' AND e.created_at>=?", g.I("id"), dayStart(start, z))
	days := map[string]*Pace{}
	order := []string{}
	for d := start; d <= today; d = addDays(d, 1) {
		if !off(d) {
			days[d] = &Pace{}
			order = append(order, d)
		}
	}
	for _, e := range es {
		d := dayOf(e.I("created_at"), z)
		p := days[d]
		if p == nil { // work on a day off counts for the next working day
			i, _ := slices.BinarySearch(order, d)
			if i >= len(order) {
				continue
			}
			p = days[order[i]]
		}
		was, now := isOpen(e.S("was")), isOpen(e.S("now"))
		switch {
		case was && !now:
			p.Closed++
		case !was && now && d != first:
			p.Added++
		}
	}
	past := []Pace{}
	for _, d := range order {
		past = append(past, *days[d])
	}
	return Foretell(opens, past, today, off, uint64(g.I("id"))*1000003+uint64(opens))
}

// daysOff tells on which days nobody works.
func (s *service) daysOff(ws int64) func(string) bool {
	rs, _ := s.a.DB.All("SELECT first_day,last_day FROM days_off WHERE workspace_id=?", ws)
	return func(d string) bool {
		return slices.ContainsFunc(rs, func(r Row) bool { return r.S("first_day") <= d && d <= r.S("last_day") })
	}
}

const mostNodes = 800

func (s *service) treeData(c *ctx) error {
	g, err := goalOf(s.a.DB, c, c.ID("id"))
	if err != nil {
		return err
	}
	ts, err := s.a.DB.All("SELECT id,n,title,cause_task,status,origin,merged_into FROM tasks WHERE goal_id=? ORDER BY n LIMIT ?", g.I("id"), mostNodes)
	if err != nil {
		return err
	}
	es, err := s.a.DB.All("SELECT task_id AS t,now AS s,created_at AS at,user_id AS u,what AS w FROM events WHERE goal_id=? AND now<>'' AND task_id>0 ORDER BY id", g.I("id"))
	if err != nil {
		return err
	}
	names, used := s.names(c.WSID()), map[string]string{}
	for _, e := range es {
		if n := names[e.I("u")]; n != "" {
			used[e.S("u")] = n
		}
	}
	return c.JSON(200, Row{"goal": g.S("title"), "from": g.I("created_at"), "tasks": ts, "events": es, "names": used})
}

// noFormula keeps spreadsheet programs from running a text.
func noFormula(rec []string) []string {
	for i := range rec {
		if formulaStart(rec[i]) {
			if _, err := strconv.ParseFloat(rec[i], 64); err != nil {
				rec[i] = "'" + rec[i]
			}
		}
	}
	return rec
}

func (s *service) exportGoals(c *ctx) error {
	gs, err := s.a.DB.All("SELECT g.*,(SELECT COUNT(*) FROM tasks t WHERE t.goal_id=g.id AND t.status IN ('open','working','checking')) opens,(SELECT COUNT(*) FROM tasks t WHERE t.goal_id=g.id AND t.status='done') dones FROM goals g WHERE g.workspace_id=? AND "+seen+" ORDER BY g.id", append([]any{c.WSID()}, seenArgs(c)...)...)
	if err != nil {
		return err
	}
	names := s.names(c.WSID())
	c.W.Header().Set("Content-Type", "text/csv; charset=utf-8")
	c.W.Header().Set("Content-Disposition", `attachment; filename="goals.csv"`)
	w := csv.NewWriter(c.W)
	_ = w.Write([]string{"id", "title", "outcome", "status", "lead", "open tasks", "finished tasks", "measure", "now", "target", "ends on", "how it ended"})
	for _, g := range gs {
		now, to := "", ""
		if g.S("measure") != "" {
			now, to = g.S("m_now"), g.S("m_to")
		}
		_ = w.Write(noFormula([]string{g.S("id"), g.S("title"), g.S("outcome"), g.S("status"), names[g.I("user_id")], g.S("opens"), g.S("dones"), g.S("measure"), now, to, g.S("ends_on"), g.S("verdict")}))
	}
	w.Flush()
	return w.Error()
}

func (s *service) exportCSV(c *ctx) error {
	g, err := goalOf(s.a.DB, c, c.ID("id"))
	if err != nil {
		return err
	}
	b, err := s.board(s.a.DB, g)
	if err != nil {
		return err
	}
	rank := map[int64]Ranked{}
	for _, r := range b.Ranked {
		rank[r.ID] = r
	}
	names := s.names(c.WSID())
	c.W.Header().Set("Content-Type", "text/csv; charset=utf-8")
	c.W.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="goal-%d.csv"`, g.I("id")))
	w := csv.NewWriter(c.W)
	_ = w.Write([]string{"number", "place", "score", "status", "title", "why", "caused by", "done when", "needs", "after", "value", "effort", "due", "who", "reason"})
	for _, t := range b.Tasks {
		r := rank[t.I("id")]
		place, score := "", ""
		if r.Rank > 0 {
			place, score = strconv.FormatInt(r.Rank, 10), strconv.FormatInt(r.Score, 10)
		}
		rec := []string{t.S("n"), place, score, t.S("status"), t.S("title"), t.S("why"), cause(t, b.By, names), t.S("proof"), t.S("material"), b.numbers(b.Needs[t.I("id")]), t.S("value"), t.S("effort"), t.S("due"), names[t.I("assignee")], t.S("reason")}
		_ = w.Write(noFormula(rec))
	}
	w.Flush()
	return w.Error()
}

func (s *service) exportText(c *ctx) error {
	g, err := goalOf(s.a.DB, c, c.ID("id"))
	if err != nil {
		return err
	}
	b, err := s.board(s.a.DB, g)
	if err != nil {
		return err
	}
	rs, err := s.a.DB.All("SELECT * FROM results WHERE goal_id=? AND status='accepted' ORDER BY id", g.I("id"))
	if err != nil {
		return err
	}
	last := map[int64]Row{}
	for _, r := range rs {
		last[r.I("task_id")] = r
	}
	names := s.names(c.WSID())
	var o strings.Builder
	fmt.Fprintf(&o, "# %s\n\n%s\n\n", g.S("title"), g.S("outcome"))
	if g.S("verdict") != "" {
		fmt.Fprintf(&o, "How it ended: %s\n\n", g.S("verdict"))
	}
	fs, err := s.a.DB.All("SELECT f.*,t.n FROM facts f LEFT JOIN tasks t ON t.id=f.task_id WHERE f.goal_id=? AND f.status='current' ORDER BY f.id", g.I("id"))
	if err != nil {
		return err
	}
	if len(fs) > 0 {
		o.WriteString("## Facts\n\n")
		for _, f := range fs {
			fmt.Fprintf(&o, "- %s", f.S("text"))
			if f.I("n") > 0 {
				fmt.Fprintf(&o, " (from #%d)", f.I("n"))
			}
			o.WriteString("\n")
		}
		o.WriteString("\n")
	}
	o.WriteString("## Open, in order\n\n")
	for _, r := range b.Ranked {
		t := b.By[r.ID]
		fmt.Fprintf(&o, "%d. #%d %s\n   Why: %s\n", r.Rank, r.N, t.S("title"), t.S("why"))
	}
	o.WriteString("\n## Finished\n")
	for _, t := range b.Tasks {
		if t.S("status") == done {
			fmt.Fprintf(&o, "\n### #%d %s\n\nWhy: %s (%s)\n\n%s\n", t.I("n"), t.S("title"), t.S("why"), cause(t, b.By, names), last[t.I("id")].S("body"))
		}
	}
	c.W.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	c.W.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="goal-%d.md"`, g.I("id")))
	_, err = c.W.Write([]byte(o.String()))
	return err
}

// formulaStart tells whether a spreadsheet could run the text as a formula, also after blanks or with full-width signs.
func formulaStart(s string) bool {
	t := strings.TrimLeft(s, " \t\r\n\u00a0\ufeff\u3000")
	return t != "" && strings.ContainsRune("=+-@＝＋－＠", []rune(t)[0]) || s != "" && strings.ContainsRune("\t\r", rune(s[0]))
}
