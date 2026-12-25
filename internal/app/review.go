package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/imranbru99/babyagi-alternative-source-code/internal/platform"
)

// desk is the first page after signing in: what waits for this person.
func (s *service) desk(c *ctx) (string, Row, error) {
	d := Row{"Title": "My desk", "Names": s.names(c.WSID())}
	var err error
	q := func(k, sql string, args ...any) {
		if err == nil {
			d[k], err = s.a.DB.All(sql, append(args, seenArgs(c)...)...)
		}
	}
	live := " AND g.status IN ('active','paused') AND " + seen
	q("Mine", "SELECT t.*,g.title AS goal,(SELECT r.note FROM results r WHERE r.task_id=t.id AND r.status='returned' ORDER BY r.id DESC LIMIT 1) AS returned FROM tasks t JOIN goals g ON g.id=t.goal_id WHERE g.workspace_id=? AND t.assignee=? AND t.status='working'"+live+" ORDER BY t.due='',t.due,t.id LIMIT 40", c.WSID(), c.UID())
	q("Check", "SELECT t.*,g.title AS goal,r.user_id AS author,r.id AS result FROM tasks t JOIN goals g ON g.id=t.goal_id JOIN results r ON r.task_id=t.id AND r.status='sent' WHERE g.workspace_id=? AND t.status='checking' AND NOT (g.check_by='other' AND r.user_id=?)"+live+" ORDER BY r.id LIMIT 40", c.WSID(), c.UID())
	q("Asked", "SELECT h.*,t.n,t.title,g.title AS goal FROM handovers h JOIN tasks t ON t.id=h.task_id JOIN goals g ON g.id=t.goal_id WHERE h.status='asked' AND g.workspace_id=? AND h.to_id=?"+live+" ORDER BY h.id", c.WSID(), c.UID())
	q("Goals", "SELECT g.*,(SELECT COUNT(*) FROM tasks t WHERE t.goal_id=g.id AND t.status IN ('open','working','checking')) AS opens,(SELECT COUNT(*) FROM tasks t WHERE t.goal_id=g.id AND t.status='proposed') AS waits,(SELECT COUNT(*) FROM doubts x WHERE x.goal_id=g.id AND x.status='open') AS doubts,(SELECT COUNT(*) FROM results r WHERE r.goal_id=g.id AND r.unread=1) AS unread FROM goals g WHERE g.workspace_id=?"+live+" ORDER BY g.user_id=?2 DESC,g.id DESC LIMIT 30", c.WSID())
	if err == nil {
		for _, t := range d["Mine"].([]Row) {
			t["due_say"] = sayDay(t.S("due"))
		}
	}
	return "desk", d, err
}

func (s *service) reviewRoutes() {
	a := s.a
	a.Member("GET /app/review", "viewer", s.week)
	a.Member("POST /app/review/note", "viewer", func(c *ctx) error {
		w := c.F("week")
		if !validDay(w) || monday(w) != w {
			return userErr("Choose a week.")
		}
		if _, err := a.DB.Run("INSERT INTO week_notes(workspace_id,user_id,week,body,updated_at) VALUES(?,?,?,?,?) ON CONFLICT(workspace_id,user_id,week) DO UPDATE SET body=excluded.body,updated_at=excluded.updated_at", c.WSID(), c.UID(), w, clean(c.F("body"), 10000), s.now()); err != nil {
			return err
		}
		return c.Go("/app/review?week="+w, "Saved. Only you see this note.")
	})
}

// week shows what changed in seven days, in the time zone of the reader.
func (s *service) week(c *ctx) error {
	z := zone(c.User.S("timezone"))
	this := monday(dayOf(s.now(), z))
	w := this
	if v := c.F("week"); validDay(v) {
		w = monday(v)
	}
	from, to := dayStart(w, z), dayStart(addDays(w, 7), z)
	d := Row{"Title": "Weekly review", "Week": w, "From": sayDay(w), "To": sayDay(addDays(w, 6)), "Prev": addDays(w, -7), "Next": addDays(w, 7), "Last": w >= this, "Names": s.names(c.WSID())}
	var err error
	q := func(k, sql string, args ...any) {
		if err == nil {
			d[k], err = s.a.DB.All(sql, append(append([]any{c.WSID()}, seenArgs(c)...), args...)...)
		}
	}
	at := " AND e.created_at>=? AND e.created_at<? "
	ev := "FROM events e JOIN goals g ON g.id=e.goal_id JOIN tasks t ON t.id=e.task_id WHERE g.workspace_id=? AND " + seen + at
	q("Done", "SELECT e.*,t.n,t.title,g.title AS goal,(SELECT r.body FROM results r WHERE r.task_id=t.id AND r.status='accepted' ORDER BY r.id DESC LIMIT 1) AS body,(SELECT r.unread FROM results r WHERE r.task_id=t.id AND r.status='accepted' ORDER BY r.id DESC LIMIT 1) AS unread "+ev+"AND e.now='done' AND t.status='done' ORDER BY g.id,e.id LIMIT 200", from, to)
	q("Gone", "SELECT e.*,t.n,t.title,g.title AS goal "+ev+"AND e.now IN ('dropped','declined','postponed','merged') ORDER BY g.id,e.id LIMIT 200", from, to)
	q("Back", "SELECT e.*,t.n,t.title,g.title AS goal "+ev+"AND e.what IN ('sent back','to be done again','in doubt') ORDER BY g.id,e.id LIMIT 200", from, to)
	q("Moved", "SELECT e.*,t.n,t.title,g.title AS goal "+ev+"AND e.what LIKE 'moved to place%' ORDER BY g.id,e.id LIMIT 100", from, to)
	q("Goals", "SELECT g.id,g.title,g.status,g.halt,g.measure,g.m_now,g.m_to,(SELECT COUNT(*) FROM events e WHERE e.goal_id=g.id AND e.created_at>=?5 AND e.created_at<?6 AND e.now IN ('open','working','checking') AND e.was NOT IN ('open','working','checking')) AS came,(SELECT COUNT(*) FROM events e WHERE e.goal_id=g.id AND e.created_at>=?5 AND e.created_at<?6 AND e.was IN ('open','working','checking') AND e.now NOT IN ('','open','working','checking')) AS went,(SELECT COUNT(*) FROM tasks t WHERE t.goal_id=g.id AND t.status IN ('open','working','checking')) AS opens,(SELECT COUNT(*) FROM jobs j WHERE j.goal_id=g.id AND j.paid=1 AND j.started_at>=?5 AND j.started_at<?6) AS requests,(SELECT value FROM measures m WHERE m.goal_id=g.id AND m.created_at<?5 ORDER BY m.id DESC LIMIT 1) AS before,(SELECT value FROM measures m WHERE m.goal_id=g.id AND m.created_at<?6 ORDER BY m.id DESC LIMIT 1) AS after FROM goals g WHERE g.workspace_id=?1 AND "+strings.NewReplacer("g.user_id=? OR", "g.user_id=?2 OR", "p.user_id=?)", "p.user_id=?3)", "(?=1", "(?4=1").Replace(seen)+" AND g.created_at<?6 AND (g.closed_at=0 OR g.closed_at>=?5) ORDER BY g.id", from, to)
	q("Still", "SELECT t.id,t.n,t.title,t.touched_at,t.assignee,g.title AS goal FROM tasks t JOIN goals g ON g.id=t.goal_id WHERE g.workspace_id=? AND "+seen+" AND g.status='active' AND t.status='working' AND t.job_id=0 AND t.touched_at<? ORDER BY t.touched_at LIMIT 50", s.now()-7*86400)
	if err != nil {
		return err
	}
	n, err := s.a.DB.One("SELECT body FROM week_notes WHERE workspace_id=? AND user_id=? AND week=?", c.WSID(), c.UID(), w)
	if err != nil {
		return err
	}
	d["Note"] = n.S("body")
	return c.Render("review", d)
}

// modules adds the parts that need no pages of their own.
func (s *service) modules() error {
	a := s.a
	if err := a.AddResource(&platform.Resource{Key: "recipes", Title: "Recipes", Singular: "recipe", Icon: "book", Limit: "recipes",
		Desc: "A goal that went well, ready to be started again. Everybody in the workspace can read recipes.",
		Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "purpose", Label: "When to use it", Type: "text", List: true},
			{Name: "outcome", Label: "Outcome", Type: "textarea", Help: "Filled in when a goal is started from this recipe."},
			{Name: "steps", Label: "Steps", Type: "textarea", Required: true, Help: "Number the steps 1, 2, 3. Under each title: why, done when (one line for each point), and if you like needs, value (1-5), effort (1-5) and after (step numbers)."},
		},
		Check: func(_ *ctx, r Row) error {
			ss, err := ReadSteps(r.S("steps"))
			r["steps"] = WriteSteps(ss)
			r["name"], r["purpose"], r["outcome"] = line(r.S("name"), 200), line(r.S("purpose"), 400), clean(r.S("outcome"), 1000)
			if err == nil && r.S("name") == "" {
				err = userErr("The recipe needs a name.")
			}
			return err
		},
		Show: func(c *ctx, r Row) error {
			ss, _ := ReadSteps(r.S("steps"))
			rows := []Row{}
			for _, x := range ss {
				rows = append(rows, Row{"title": x.Title, "why": x.Why, "proofs": lines(x.Proof), "needs": x.Material, "value": x.Value, "effort": x.Effort, "after": x.Needs})
			}
			return c.Render("recipe", Row{"Title": r.S("name"), "Rec": r, "Steps": rows, "Write": c.Can("editor")})
		}}); err != nil {
		return err
	}
	if err := a.AddResource(&platform.Resource{Key: "days_off", Title: "Days off", Singular: "day off", Icon: "clock", Order: "first_day DESC",
		Desc: "Days on which nobody works on goals. The forecast leaves them out, backwards and forwards.",
		Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "first_day", Label: "First day", Type: "date", Required: true, List: true},
			{Name: "last_day", Label: "Last day", Type: "date", Required: true, List: true},
		},
		Check: func(_ *ctx, r Row) error {
			r["name"] = line(r.S("name"), 200)
			switch n := daysBetween(r.S("first_day"), r.S("last_day")); {
			case r.S("name") == "":
				return userErr("Give the days a name.")
			case !validDay(r.S("first_day")) || !validDay(r.S("last_day")):
				return userErr("Enter both days as dates.")
			case n < 0:
				return userErr("The last day is before the first.")
			case n > 366:
				return userErr("More than a year off is a different plan.")
			}
			return nil
		}}); err != nil {
		return err
	}
	a.Member("POST /app/goals/{id}/recipe", "editor", s.makeRecipe)
	return nil
}

// makeRecipe turns the finished tasks of a goal into a recipe, in the order in which they were finished.
func (s *service) makeRecipe(c *ctx) error {
	g, err := goalOf(s.a.DB, c, c.ID("id"))
	if err != nil {
		return err
	}
	if g.S("status") != "finished" {
		return userErr("A recipe is made from a goal that was finished.")
	}
	if g.B("private") {
		if !leads(c, g) || g.I("user_id") != c.UID() {
			return platform.ErrForbidden
		}
		if c.F("sure") != "1" {
			return userErr("This goal is closed to others, but everybody in the workspace can read a recipe. Tick the box if that is fine.")
		}
	}
	if lim := s.a.PlanOf(c.WS).Limits["recipes"]; lim >= 0 && s.a.DB.Int("SELECT COUNT(*) FROM recipes WHERE workspace_id=?", c.WSID()) >= lim {
		return userErr(fmt.Sprintf("Your plan includes %d recipes. Upgrade to add more.", lim))
	}
	ts, err := s.a.DB.All("SELECT * FROM tasks WHERE goal_id=? AND status='done' ORDER BY done_n LIMIT 100", g.I("id"))
	if err != nil {
		return err
	}
	if len(ts) == 0 {
		return userErr("No task of this goal was finished.")
	}
	needs, err := needsOf(s.a.DB, g.I("id"))
	if err != nil {
		return err
	}
	at := map[int64]int{}
	for i, t := range ts {
		at[t.I("id")] = i + 1
	}
	steps := []Step{}
	for _, t := range ts {
		st := Step{Title: t.S("title"), Why: t.S("why"), Proof: t.S("proof"), Material: t.S("material"), Value: t.I("value"), Effort: t.I("effort")}
		for _, n := range needs[t.I("id")] {
			if at[n] > 0 {
				st.Needs = append(st.Needs, at[n])
			}
		}
		steps = append(steps, st)
	}
	id, err := s.a.DB.Insert("recipes", Row{"workspace_id": c.WSID(), "created_by": c.UID(), "created_at": s.now(), "updated_at": s.now(), "name": g.S("title"), "purpose": "Made from a finished goal", "outcome": g.S("outcome"), "steps": WriteSteps(steps)})
	if err != nil {
		return err
	}
	c.Audit("recipe.create", strconv.FormatInt(id, 10))
	return c.Go(fmt.Sprintf("/app/recipes/%d", id), "Made. Read the steps once: names and dates of the old goal may still be in them.")
}
