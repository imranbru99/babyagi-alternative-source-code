package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/babyagi-alternative-source-code/internal/agent"
	"github.com/imranbru99/babyagi-alternative-source-code/internal/platform"
)

// insert adds a task with the next number of the goal.
func (a *act) insert(t Row, what string) (int64, error) {
	if a.Int("SELECT COUNT(*) FROM tasks WHERE goal_id=?", a.g.I("id")) >= 10000 {
		return 0, userErr("A goal holds at most 10,000 tasks.")
	}
	t["goal_id"], t["n"], t["created_at"], t["touched_at"] = a.g.I("id"), a.Int("SELECT COALESCE(MAX(n),0)+1 FROM tasks WHERE goal_id=?", a.g.I("id")), a.s.now(), a.s.now()
	id, err := a.Insert("tasks", t)
	if err != nil {
		return 0, err
	}
	return id, a.log(id, what, "", t.S("status"), t.S("reason"))
}

// prints prepares every title of the goal for comparing.
func (a *act) prints(except int64) (map[int64]Print, map[int64]Row, error) {
	ts, err := a.All("SELECT id,n,title,status FROM tasks WHERE goal_id=? AND id<>? AND status<>'merged'", a.g.I("id"), except)
	ps, by := map[int64]Print{}, map[int64]Row{}
	for _, t := range ts {
		ps[t.I("id")], by[t.I("id")] = print3(t.S("title")), t
	}
	return ps, by, err
}

// readTask checks the form of a task.
func readTask(get func(string) string) (Row, error) {
	t := Row{"title": line(get("title"), 200), "why": line(get("why"), 1000), "proof": strings.Join(lines(clean(get("proof"), 2000)), "\n"), "material": clean(get("material"), 1000), "due": strings.TrimSpace(get("due")), "doer": get("doer")}
	switch {
	case t.S("title") == "":
		return nil, userErr("The task needs a title.")
	case t.S("why") == "":
		return nil, userErr("Say why this task exists. A task without a reason does not get on the list.")
	case t.S("proof") == "":
		return nil, userErr("Say what “done” means, so that anybody can check it.")
	case len(lines(t.S("proof"))) > 8:
		return nil, userErr("Use at most 8 lines for “done when”. A task with more is several tasks.")
	case t.S("due") != "" && !validDay(t.S("due")):
		return nil, userErr("Enter the date as a date.")
	}
	if t.S("doer") == "" {
		t["doer"] = "person"
	}
	if !slices.Contains([]string{"person", "both", "model"}, t.S("doer")) {
		return nil, userErr("Choose who does the task.")
	}
	for _, k := range []string{"value", "effort"} {
		v := get(k)
		if v == "" {
			v = "3"
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 || n > 5 {
			return nil, userErr("Value and effort go from 1 to 5.")
		}
		t[k] = n
	}
	return t, nil
}

// waitFor sets what a task waits for, from numbers such as "3, #7".
func (a *act) waitFor(task int64, text string) error {
	want := []int64{}
	for _, p := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' || r == ';' || r == '\n' }) {
		n, err := strconv.ParseInt(strings.TrimPrefix(p, "#"), 10, 64)
		if err != nil {
			return userErr("Write the numbers of the tasks it waits for, for example 3, 7.")
		}
		t, err := a.One("SELECT id,status,merged_into FROM tasks WHERE goal_id=? AND n=?", a.g.I("id"), n)
		if err != nil {
			return err
		}
		if t == nil {
			return userErr(fmt.Sprintf("There is no task #%d in this goal.", n))
		}
		if t.S("status") == merged {
			t, _ = a.One("SELECT id,status FROM tasks WHERE id=?", t.I("merged_into"))
		}
		if !slices.Contains(want, t.I("id")) {
			want = append(want, t.I("id"))
		}
	}
	if len(want) > 50 {
		return userErr("A task can wait for at most 50 others.")
	}
	if err := a.Run("DELETE FROM needs WHERE task_id=?", task); err != nil {
		return err
	}
	return a.need(task, want)
}

// need adds dependencies and refuses circles.
func (a *act) need(task int64, want []int64) error {
	all, err := needsOf(a, a.g.I("id"))
	if err != nil {
		return err
	}
	for _, n := range want {
		if ring := Circle(all, task, n); ring != nil {
			say := []string{}
			for _, id := range ring {
				say = append(say, fmt.Sprintf("#%d", a.Int("SELECT n FROM tasks WHERE id=?", id)))
			}
			if len(ring) == 1 {
				return userErr("A task cannot wait for itself.")
			}
			return userErr("That would be a circle in which no task could start: " + strings.Join(say, " waits for ") + " waits for " + say[0] + ".")
		}
		all[task] = append(all[task], n)
		if err := a.Run("INSERT OR IGNORE INTO needs(task_id,need_id) VALUES(?,?)", task, n); err != nil {
			return err
		}
	}
	return nil
}

// twinError reports a task that looks like one that exists.
type twinError struct {
	n, score      int64
	title, status string
}

func (e twinError) Error() string {
	if e.score == 100 {
		return fmt.Sprintf("This is the same as #%d “%s” (%s).", e.n, short(e.title), e.status)
	}
	return fmt.Sprintf("This looks like #%d “%s” (%s), %d%% alike.", e.n, short(e.title), e.status, e.score)
}

// add puts a task of a person on the list. When the list is full, it waits as a proposal.
func (s *service) add(c *ctx, goal int64, t Row, after string, causeID int64, anyway bool) (int64, string, error) {
	id, msg := int64(0), "Added to the list."
	err := s.do(c, goal, func(x *act) error {
		if closed(x.g) {
			return isClosed
		}
		ps, by, err := x.prints(0)
		if err != nil {
			return err
		}
		if w := Likest(print3(t.S("title")), ps); w.Score >= alike {
			if !anyway {
				o := by[w.ID]
				return twinError{o.I("n"), w.Score, o.S("title"), o.S("status")}
			}
			t["twin"], t["twin_score"] = w.ID, w.Score
		}
		t["cause"], t["origin"], t["status"] = "person", c.UID(), open
		if causeID > 0 {
			p, err := x.task(causeID)
			if err != nil {
				return userErr("The task that caused this one is not in this goal.")
			}
			t["cause"], t["cause_task"], t["depth"] = "result", causeID, p.I("depth")+1
		}
		if x.openCount() >= x.g.I("max_open") {
			t["status"] = proposed
			msg = fmt.Sprintf("The list is full (%d open tasks), so this one waits as a proposal.", x.g.I("max_open"))
		}
		if id, err = x.insert(t, "added"); err != nil {
			return err
		}
		return x.waitFor(id, after)
	})
	return id, msg, err
}

// typedTask shows the form again with everything the person wrote when it could not be saved.
func (s *service) typedTask(c *ctx, t Row, goal int64, err error) error {
	if u := platform.UserError(""); !errors.As(err, &u) {
		return err
	}
	g, gone := goalOf(s.a.DB, c, goal)
	if gone != nil {
		return gone
	}
	if closed(g) {
		return err
	}
	for _, k := range []string{"title", "why", "proof", "material", "value", "effort", "due", "doer", "after"} {
		t[k] = c.F(k)
	}
	c.W.WriteHeader(422)
	return s.taskForm(c, g, t, Row{"Say": err.Error()})
}

func (s *service) taskForm(c *ctx, g, t Row, d Row) error {
	d["T"] = t
	if id := t.I("cause_task"); id > 0 {
		d["Cause"], _ = s.a.DB.One("SELECT id,n,title FROM tasks WHERE id=? AND goal_id=?", id, g.I("id"))
	}
	return s.page(c, "taskform", g, "list", d)
}

// taskAnd loads a task with its goal when this person may see it.
func (s *service) taskAnd(c *ctx, id int64) (g, t Row, err error) {
	if g, err = goalOf(s.a.DB, c, s.goalOfTask(id)); err != nil {
		return nil, nil, err
	}
	t, err = s.a.DB.One("SELECT * FROM tasks WHERE id=?", id)
	if err == nil && t == nil {
		err = platform.ErrNotFound
	}
	return g, t, err
}

// on changes one task of a running or paused goal.
func (s *service) on(c *ctx, msg string, fn func(*act, Row) error) error {
	id := c.ID("id")
	return s.back(c, msg, s.do(c, s.goalOfTask(id), func(x *act) error {
		if closed(x.g) {
			return isClosed
		}
		t, err := x.task(id)
		if err != nil {
			return err
		}
		return fn(x, t)
	}))
}

func (s *service) taskRoutes() {
	a := s.a
	a.Member("GET /app/goals/{id}/tasks/new", "editor", func(c *ctx) error {
		g, err := goalOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		if closed(g) {
			return isClosed
		}
		t := Row{"value": 3, "effort": 3, "doer": "person", "cause_task": (Row{"n": c.F("because")}).I("n"), "title": line(c.F("title"), 200)}
		return s.taskForm(c, g, t, Row{})
	})
	a.Member("POST /app/goals/{id}/tasks", "editor", func(c *ctx) error {
		t, err := readTask(c.F)
		if err != nil {
			return s.typedTask(c, Row{"cause_task": c.F("because")}, c.ID("id"), err)
		}
		because := (Row{"n": c.F("because")}).I("n")
		id, msg, err := s.add(c, c.ID("id"), t, c.F("after"), because, c.F("anyway") == "1")
		if tw := (twinError{}); errors.As(err, &tw) {
			g, err := goalOf(a.DB, c, c.ID("id"))
			if err != nil {
				return err
			}
			t["after"], t["cause_task"] = c.F("after"), because
			c.W.WriteHeader(409)
			return s.taskForm(c, g, t, Row{"Twin": tw.Error(), "TwinN": tw.n})
		}
		if err != nil {
			return s.typedTask(c, Row{"cause_task": because}, c.ID("id"), err)
		}
		if c.F("more") == "1" {
			return c.Go(fmt.Sprintf("/app/goals/%d/tasks/new", c.ID("id")), msg)
		}
		return c.Go(fmt.Sprintf("/app/goals/%d#t%d", c.ID("id"), id), msg)
	})
	a.Member("GET /app/tasks/{id}", "viewer", s.taskPage)
	a.Member("GET /app/tasks/{id}/edit", "editor", func(c *ctx) error {
		g, t, err := s.taskAnd(c, c.ID("id"))
		if err != nil {
			return err
		}
		if closed(g) || t.S("status") == done || t.S("status") == merged {
			return userErr("A finished task is not changed. Its history has to stay true.")
		}
		ns, _ := a.DB.All("SELECT t.n FROM needs x JOIN tasks t ON t.id=x.need_id WHERE x.task_id=? ORDER BY t.n", t.I("id"))
		say := []string{}
		for _, n := range ns {
			say = append(say, n.S("n"))
		}
		t["after"] = strings.Join(say, ", ")
		return s.taskForm(c, g, t, Row{})
	})
	a.Member("POST /app/tasks/{id}", "editor", func(c *ctx) error {
		id := c.ID("id")
		_, old, err := s.taskAnd(c, id)
		if err != nil {
			return err
		}
		n, err := readTask(c.F)
		if err != nil {
			return s.typedTask(c, old, old.I("goal_id"), err)
		}
		rev, _ := strconv.ParseInt(c.F("rev"), 10, 64)
		err = s.do(c, s.goalOfTask(id), func(x *act) error {
			t, err := x.task(id)
			if err != nil {
				return err
			}
			if closed(x.g) || t.S("status") == done || t.S("status") == merged {
				return userErr("A finished task is not changed. Its history has to stay true.")
			}
			if t.I("rev") != rev {
				return userErr("This task changed while you were writing. Nothing was saved. Compare your text with the task as it is now, then save again if yours is right.")
			}
			said := []string{}
			for _, k := range []string{"title", "why", "proof", "material", "value", "effort", "due", "doer"} {
				if t.S(k) != n.S(k) {
					said = append(said, map[string]string{"material": "needs"}[k]+map[bool]string{true: k}[k != "material"])
				}
			}
			if n.S("title") != t.S("title") {
				n["twin"], n["twin_score"] = 0, 0
			}
			n["hold"], n["tries"], n["touched_at"] = 0, 0, s.now()
			if err := x.set(id, n); err != nil {
				return err
			}
			if err := x.waitFor(id, c.F("after")); err != nil {
				return err
			}
			return x.log(id, "changed", "", "", strings.Join(said, ", "))
		})
		if err != nil {
			if _, now, e := s.taskAnd(c, id); e == nil && now.S("status") != done && now.S("status") != merged {
				return s.typedTask(c, now, now.I("goal_id"), err)
			}
			return err
		}
		return c.Go(fmt.Sprintf("/app/tasks/%d", id), "Saved.")
	})
	a.Member("POST /app/tasks/{id}/take", "editor", func(c *ctx) error {
		return s.on(c, "It is yours now.", func(x *act, t Row) error { return x.take(t, "") })
	})
	a.Member("POST /app/tasks/{id}/putback", "editor", func(c *ctx) error {
		return s.on(c, "Back on the list.", func(x *act, t Row) error {
			if t.S("status") != working || t.I("assignee") == 0 {
				return userErr("Nobody is working on this task.")
			}
			if t.I("assignee") != x.uid && !leads(c, x.g) {
				return platform.ErrForbidden
			}
			x.notify(t.I("assignee"), c.User.S("name")+" put #"+t.S("n")+" back on the list", fmt.Sprintf("/app/tasks/%d", t.I("id")))
			return x.move(t, open, "put back", c.F("note"), Row{"assignee": 0})
		})
	})
	a.Member("POST /app/tasks/{id}/yes", "editor", func(c *ctx) error {
		return s.on(c, "On the list.", func(x *act, t Row) error { return x.yes(t) })
	})
	a.Member("POST /app/tasks/{id}/no", "editor", func(c *ctx) error {
		return s.on(c, "Declined. The same idea will not be proposed again.", func(x *act, t Row) error {
			if t.S("status") != proposed {
				return userErr("Somebody decided about this proposal a moment ago.")
			}
			return x.move(t, declined, "declined", c.F("reason"), Row{"reason": line(c.F("reason"), 500)})
		})
	})
	a.Member("POST /app/tasks/{id}/drop", "editor", func(c *ctx) error {
		why := line(c.F("reason"), 500)
		if why == "" {
			return userErr("Say why it is dropped. Somebody will ask.")
		}
		return s.on(c, "Dropped, with your reason.", func(x *act, t Row) error { return x.drop(t, why) })
	})
	a.Member("POST /app/tasks/{id}/postpone", "editor", func(c *ctx) error {
		until, why := c.F("until"), line(c.F("reason"), 500)
		return s.on(c, "Postponed. It comes back by itself.", func(x *act, t Row) error { return x.postpone(t, until, why) })
	})
	a.Member("POST /app/tasks/{id}/bring", "editor", func(c *ctx) error {
		return s.on(c, "Back on the list.", func(x *act, t Row) error {
			switch t.S("status") {
			case postponed, dropped, declined:
			default:
				return userErr("This task is not postponed, dropped or declined.")
			}
			if x.openCount() >= x.g.I("max_open") {
				return userErr(fmt.Sprintf("The list is full (%d open tasks). Finish, drop or postpone one first.", x.g.I("max_open")))
			}
			return x.move(t, open, "brought back", "", Row{"until": "", "reason": ""})
		})
	})
	a.Member("POST /app/tasks/{id}/place", "editor", func(c *ctx) error {
		why := line(c.F("reason"), 500)
		n, err := strconv.ParseInt(c.F("place"), 10, 64)
		if err != nil || n < 0 || n > 10000 {
			return userErr("Enter a place: 1 is the top of the list.")
		}
		if n > 0 && why == "" {
			return userErr("Say why you overrule the calculated order. The reason is shown next to the task.")
		}
		return s.on(c, map[bool]string{true: "Moved, with your reason.", false: "Back to the calculated place."}[n > 0], func(x *act, t Row) error {
			if !isOpen(t.S("status")) {
				return userErr("Only open tasks have a place.")
			}
			if n == 0 {
				if err := x.set(t.I("id"), Row{"place": 0, "place_why": "", "place_by": 0, "placed_at": 0}); err != nil {
					return err
				}
				return x.log(t.I("id"), "back to the calculated place", "", "", "")
			}
			if err := x.set(t.I("id"), Row{"place": n, "place_why": why, "place_by": x.uid, "placed_at": s.now()}); err != nil {
				return err
			}
			return x.log(t.I("id"), fmt.Sprintf("moved to place %d", n), "", "", why)
		})
	})
	a.Member("POST /app/tasks/{id}/remark", "editor", func(c *ctx) error {
		body := clean(c.F("body"), 4000)
		if body == "" {
			return userErr("Write something first.")
		}
		if !a.Allow(fmt.Sprintf("remark:%d", c.UID()), 60, time.Hour) {
			return userErr("That was a lot at once. Try again later.")
		}
		return s.on(c, "Added.", func(x *act, t Row) error {
			if _, err := x.Insert("remarks", Row{"task_id": t.I("id"), "user_id": x.uid, "body": body, "created_at": s.now()}); err != nil {
				return err
			}
			for _, u := range slices.Compact([]int64{t.I("assignee"), x.g.I("user_id")}) {
				x.notify(u, c.User.S("name")+" wrote something about #"+t.S("n"), fmt.Sprintf("/app/tasks/%d#remarks", t.I("id")))
			}
			return nil
		})
	})
	a.Member("POST /app/tasks/{id}/pages", "editor", s.attach)
	a.Member("POST /app/tasks/{id}/pages/{page}/delete", "editor", func(c *ctx) error {
		return s.on(c, "Removed.", func(x *act, t Row) error {
			return x.Run("DELETE FROM pages WHERE id=? AND task_id=?", c.ID("page"), t.I("id"))
		})
	})
	a.Member("POST /app/tasks/{id}/handover", "editor", func(c *ctx) error {
		to, note := (Row{"n": c.F("to")}).I("n"), clean(c.F("note"), 2000)
		return s.on(c, "Asked. Until the answer, nothing changes.", func(x *act, t Row) error { return x.hand(c, t, to, note) })
	})
	a.Member("POST /app/handovers/{id}/{answer}", "editor", s.answer)
	a.Member("GET /app/handover", "viewer", s.handover)
	a.Member("POST /app/handover", "editor", func(c *ctx) error {
		_ = c.F("to")
		to, note, n := (Row{"n": c.F("to")}).I("n"), clean(c.F("note"), 2000), 0
		if note == "" {
			return userErr("Write what the next person has to know.")
		}
		var last error
		for i, v := range c.R.PostForm["task"] {
			id, _ := strconv.ParseInt(v, 10, 64)
			if i >= 200 {
				break
			}
			err := s.do(c, s.goalOfTask(id), func(x *act) error {
				t, err := x.task(id)
				if err != nil {
					return err
				}
				if closed(x.g) || t.I("assignee") != c.UID() {
					return platform.ErrForbidden
				}
				return x.hand(c, t, to, note)
			})
			if err == nil {
				n++
			} else {
				last = err
			}
		}
		if n == 0 {
			if last != nil {
				return last
			}
			return userErr("Tick the tasks you want to hand over.")
		}
		msg := plural(int64(n), "task") + " offered."
		if last != nil {
			msg += " At least one could not be offered, for example because the goal is closed to that person."
		}
		return c.Go("/app/handover", msg)
	})
}

// take gives a free task to the person. Only one of two people who click at the same time gets it.
func (a *act) take(t Row, note string) error {
	if !a.active() {
		return notActive
	}
	if t.S("status") == working && t.I("job_id") > 0 {
		// a person may take a task away from the model; the answer that is on its way is kept as a draft
		return a.move(t, working, "took over from the model", note, Row{"assignee": a.uid, "job_id": 0})
	}
	if t.S("status") != open {
		if n := namesOf(a, a.g.I("workspace_id"))[t.I("assignee")]; t.S("status") == working && n != "" && t.I("assignee") != a.uid {
			return userErr(n + " has already taken this task.")
		}
		return userErr("This task is not free any more.")
	}
	b, err := a.s.board(a, a.g)
	if err != nil {
		return err
	}
	for _, r := range b.Ranked {
		if r.ID == t.I("id") && r.Blocked {
			if len(r.Stuck) > 0 {
				return userErr("This task needs " + b.numbers(r.Stuck) + ", which will not be done. Change what it waits for first.")
			}
			return userErr("This task waits for " + b.numbers(r.Waits) + ".")
		}
	}
	if err := a.Run("UPDATE handovers SET status='ended',answered_at=? WHERE task_id=? AND status='asked'", a.s.now(), t.I("id")); err != nil {
		return err
	}
	return a.move(t, working, "taken", note, Row{"assignee": a.uid})
}

// yes lets a proposal onto the list.
func (a *act) yes(t Row) error {
	if t.S("status") != proposed {
		return userErr("Somebody decided about this proposal a moment ago.")
	}
	if a.openCount() >= a.g.I("max_open") {
		return userErr(fmt.Sprintf("The list is full (%d open tasks). Finish, drop or postpone one first.", a.g.I("max_open")))
	}
	return a.move(t, open, "accepted", "", nil)
}

func (a *act) drop(t Row, why string) error {
	if s := t.S("status"); !isOpen(s) && s != postponed && s != proposed {
		return userErr("This task is not open any more.")
	}
	a.notify(t.I("assignee"), "#"+t.S("n")+" “"+short(t.S("title"))+"” was dropped", fmt.Sprintf("/app/tasks/%d", t.I("id")))
	if err := a.Run("UPDATE results SET status='kept',note='The task was dropped before anybody checked this.' WHERE task_id=? AND status='sent'", t.I("id")); err != nil {
		return err
	}
	return a.move(t, dropped, "dropped", why, Row{"reason": why, "assignee": 0, "job_id": 0, "place": 0, "place_why": "", "place_by": 0})
}

func (a *act) postpone(t Row, until, why string) error {
	if s := t.S("status"); s != open && s != working && s != proposed && s != postponed {
		return userErr("Only tasks without a result can be postponed.")
	}
	if !validDay(until) || until <= a.today() {
		return userErr("Choose a day after today.")
	}
	if why == "" {
		return userErr("Say why it can wait.")
	}
	return a.move(t, postponed, "postponed", "until "+sayDay(until)+". "+why, Row{"until": until, "reason": why, "assignee": 0, "job_id": 0})
}

// hand offers a task to a colleague. The task stays where it is until the colleague says yes.
func (a *act) hand(c *ctx, t Row, to int64, note string) error {
	switch {
	case note == "":
		return userErr("Write what the next person has to know: what is done and what is left.")
	case t.S("status") != open && t.S("status") != working:
		return userErr("Only an open task without a result can be handed over.")
	case t.I("job_id") > 0:
		return userErr("The model is working on this task. Wait for its answer, or take the task yourself first.")
	case t.S("status") == working && t.I("assignee") != a.uid && !leads(c, a.g):
		return userErr("Only the person who has the task, or the lead of the goal, can hand it over.")
	case to == t.I("assignee"):
		return userErr("This person already has the task.")
	case !allowed(a, a.g, to):
		return userErr("This person cannot work on the goal. Give them access or another role first.")
	}
	n, err := a.Changed("INSERT OR IGNORE INTO handovers(task_id,from_id,to_id,note,created_at) VALUES(?,?,?,?,?)", t.I("id"), t.I("assignee"), to, note, a.s.now())
	if err != nil {
		return err
	}
	if n == 0 {
		return userErr("Somebody has already been asked to take #" + t.S("n") + ".")
	}
	a.notify(to, c.User.S("name")+" asks you to take over #"+t.S("n")+" “"+short(t.S("title"))+"”", "/app/handover")
	return a.log(t.I("id"), "asked "+namesOf(a, a.g.I("workspace_id"))[to]+" to take it over", "", "", note)
}

func (s *service) answer(c *ctx) error {
	h, err := s.a.DB.One("SELECT * FROM handovers WHERE id=?", c.ID("id"))
	if err != nil {
		return err
	}
	if h == nil {
		return platform.ErrNotFound
	}
	how, note := c.R.PathValue("answer"), clean(c.F("note"), 1000)
	msg := map[string]string{"yes": "It is yours now.", "no": "You said no. The task stays where it was.", "withdraw": "Withdrawn."}[how]
	if msg == "" {
		return platform.ErrNotFound
	}
	err = s.do(c, s.goalOfTask(h.I("task_id")), func(x *act) error {
		if h, err = x.One("SELECT * FROM handovers WHERE id=?", h.I("id")); err != nil {
			return err
		}
		t, err := x.task(h.I("task_id"))
		if err != nil {
			return err
		}
		if how == "withdraw" && h.I("from_id") != x.uid && !leads(c, x.g) || how != "withdraw" && h.I("to_id") != x.uid {
			return platform.ErrForbidden
		}
		if h.S("status") != "asked" {
			return userErr("This request has already been answered or withdrawn.")
		}
		status := map[string]string{"yes": "taken", "no": "refused", "withdraw": "ended"}[how]
		if err := x.Run("UPDATE handovers SET status=?,answer=?,answered_at=? WHERE id=?", status, note, s.now(), h.I("id")); err != nil {
			return err
		}
		if how == "withdraw" {
			return x.log(t.I("id"), "withdrew the request to take it over", "", "", note)
		}
		ask := h.I("from_id")
		if ask == 0 {
			ask = x.g.I("user_id")
		}
		x.notify(ask, c.User.S("name")+map[string]string{"yes": " takes over #", "no": " cannot take over #"}[how]+t.S("n"), fmt.Sprintf("/app/tasks/%d", t.I("id")))
		if how == "no" {
			return x.log(t.I("id"), "said no to taking it over", "", "", note)
		}
		if t.I("assignee") != h.I("from_id") || t.S("status") != open && t.S("status") != working || t.I("job_id") > 0 {
			return userErr("The task has moved on since you were asked.")
		}
		return x.move(t, working, "took it over", note, Row{"assignee": x.uid})
	})
	if err != nil {
		return err
	}
	return c.Go("/app/handover", msg)
}

func (s *service) handover(c *ctx) error {
	mine, err := s.a.DB.All("SELECT t.*,g.title AS goal,(SELECT u.name FROM handovers h JOIN users u ON u.id=h.to_id WHERE h.task_id=t.id AND h.status='asked') AS asked FROM tasks t JOIN goals g ON g.id=t.goal_id WHERE g.workspace_id=? AND g.status IN ('active','paused') AND t.assignee=? AND t.status='working' AND "+seen+" ORDER BY g.id,t.n", append([]any{c.WSID(), c.UID()}, seenArgs(c)...)...)
	if err != nil {
		return err
	}
	hs, err := s.a.DB.All("SELECT h.*,t.n,t.title,t.goal_id,g.title AS goal FROM handovers h JOIN tasks t ON t.id=h.task_id JOIN goals g ON g.id=t.goal_id WHERE g.workspace_id=? AND (h.to_id=? OR h.from_id=?) AND "+seen+" ORDER BY h.status='asked' DESC,h.id DESC LIMIT 60", append([]any{c.WSID(), c.UID(), c.UID()}, seenArgs(c)...)...)
	if err != nil {
		return err
	}
	ms, err := s.a.DB.All("SELECT u.id,u.name FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? AND m.role<>'viewer' AND u.id<>? ORDER BY u.name", c.WSID(), c.UID())
	if err != nil {
		return err
	}
	return c.Render("handover", Row{"Title": "Hand-over", "Mine": mine, "Asked": hs, "Members": ms, "Names": s.names(c.WSID())})
}

// attach reads a public page once and keeps its text with the task. Private addresses are always refused here.
func (s *service) attach(c *ctx) error {
	g, t, err := s.taskAnd(c, c.ID("id"))
	if err != nil {
		return err
	}
	if closed(g) {
		return isClosed
	}
	adr := c.F("address")
	if len(adr) > 1000 || !strings.HasPrefix(adr, "https://") && !strings.HasPrefix(adr, "http://") {
		return userErr("Enter a full address that starts with https:// or http://.")
	}
	if s.a.DB.Int("SELECT COUNT(*) FROM pages WHERE task_id=?", t.I("id")) >= 5 {
		return userErr("A task can have 5 pages.")
	}
	if !s.a.Allow(fmt.Sprintf("page:%d", c.WSID()), 60, time.Hour) {
		return userErr("60 pages an hour are the limit. Try again later.")
	}
	w, cancel := context.WithTimeout(c.R.Context(), 25*time.Second)
	defer cancel()
	text, err := agent.Fetch(w, adr, s.near)
	if err != nil {
		slog.Info("page not read", "task", t.I("id"), "err", err)
		return userErr("The page could not be read. It must be public, answer within 25 seconds and contain text.")
	}
	if text = clean(text, 20000); text == "" {
		return userErr("The page has no readable text.")
	}
	return s.on(c, "Read and kept with this task.", func(x *act, t Row) error {
		if x.Int("SELECT COUNT(*) FROM pages WHERE task_id=?", t.I("id")) >= 5 {
			return userErr("A task can have 5 pages.")
		}
		if err := x.Run("INSERT INTO pages(task_id,user_id,address,text,created_at) VALUES(?,?,?,?,?) ON CONFLICT(task_id,address) DO UPDATE SET text=excluded.text,created_at=excluded.created_at", t.I("id"), x.uid, adr, text, s.now()); err != nil {
			return err
		}
		return x.log(t.I("id"), "attached a page", "", "", adr)
	})
}

// Check is one line of “done when” with its answer.
type Check struct {
	Line string `json:"line"`
	Met  bool   `json:"met"`
	How  string `json:"how"`
}

func checksOf(s string) []Check { cs := []Check{}; _ = json.Unmarshal([]byte(s), &cs); return cs }

func allMet(cs []Check) bool {
	return len(cs) > 0 && !slices.ContainsFunc(cs, func(c Check) bool { return !c.Met })
}

func (s *service) taskPage(c *ctx) error {
	g, t, err := s.taskAnd(c, c.ID("id"))
	if err != nil {
		return err
	}
	b, err := s.board(s.a.DB, g)
	if err != nil {
		return err
	}
	names := s.names(c.WSID())
	v := Row{}
	for k, x := range t {
		v[k] = x
	}
	v["cause_say"], v["who"], v["proofs"], v["until_say"] = cause(t, b.By, names), names[t.I("assignee")], lines(t.S("proof")), sayDay(t.S("until"))
	free := false
	for _, r := range b.Ranked {
		if r.ID == t.I("id") {
			v = s.view(b, r, names)
			free = !r.Blocked && r.Status == open
		}
	}
	v["proof_key"] = platform.Hash(t.S("proof"))[:16]
	d := Row{"T": v, "Names": names, "Free": free, "Mine": t.I("assignee") == c.UID() && t.S("status") == working, "OpenN": len(b.Ranked)}
	q := func(k, sql string, args ...any) {
		if err == nil {
			d[k], err = s.a.DB.All(sql, args...)
		}
	}
	id := t.I("id")
	q("Results", "SELECT * FROM results WHERE task_id=? ORDER BY id DESC", id)
	q("Children", "SELECT id,n,title,status FROM tasks WHERE cause_task=? ORDER BY n", id)
	q("Waiting", "SELECT t.id,t.n,t.title,t.status FROM needs x JOIN tasks t ON t.id=x.task_id WHERE x.need_id=? ORDER BY t.n", id)
	q("Needed", "SELECT t.id,t.n,t.title,t.status FROM needs x JOIN tasks t ON t.id=x.need_id WHERE x.task_id=? ORDER BY t.n", id)
	q("Pages", "SELECT id,address,length(text) AS size,created_at FROM pages WHERE task_id=? ORDER BY id", id)
	q("Remarks", "SELECT * FROM remarks WHERE task_id=? ORDER BY id LIMIT 300", id)
	q("Events", "SELECT * FROM events WHERE task_id=? ORDER BY id DESC LIMIT 100", id)
	q("Facts", "SELECT f.*,t.n FROM facts f LEFT JOIN tasks t ON t.id=f.task_id WHERE f.goal_id=? AND f.status='current' ORDER BY f.id DESC LIMIT 60", g.I("id"))
	q("Learnt", "SELECT * FROM facts WHERE task_id=? AND status<>'gone' ORDER BY id", id)
	q("DoubtRows", "SELECT d.*,f.text,f.status AS fstatus,(SELECT text FROM facts x WHERE x.old_id=f.id) AS now_text FROM doubts d JOIN facts f ON f.id=d.fact_id WHERE d.task_id=? AND d.status='open' ORDER BY d.id", id)
	q("Members", "SELECT u.id,u.name FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? AND m.role<>'viewer' AND u.id<>? ORDER BY u.name", c.WSID(), t.I("assignee"))
	q("Asked", "SELECT * FROM handovers WHERE task_id=? AND status='asked'", id)
	if err != nil {
		return err
	}
	d["Cause"], d["Twin"], d["Into"] = b.By[t.I("cause_task")], b.By[t.I("twin")], b.By[t.I("merged_into")]
	for _, r := range d["Results"].([]Row) {
		r["checklist"], r["ideas_list"] = checksOf(r.S("checks")), ideasOf(r.S("ideas"))
		r["held"], _ = s.a.DB.All("SELECT * FROM facts WHERE result_id=? AND status='held' ORDER BY id", r.I("id"))
		if r.S("status") == "sent" {
			d["Sent"] = r
		}
		if x := r.S("status"); d["Draft"] == nil && (x == "taken" || x == "returned" || x == "kept") {
			d["Draft"] = r
		}
	}
	d["May"] = c.Can("editor") && !closed(g)
	if r, _ := d["Sent"].(Row); r != nil {
		d["MayCheck"] = c.Can("editor") && !closed(g) && (g.S("check_by") == "self" || r.I("user_id") != c.UID())
	}
	return s.page(c, "task", g, "list", d)
}
