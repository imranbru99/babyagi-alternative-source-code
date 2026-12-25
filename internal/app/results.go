package app

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/imranbru99/babyagi-alternative-source-code/internal/platform"
)

func idsOf(xs []string) []int64 {
	out := []int64{}
	for _, x := range xs {
		if n, err := strconv.ParseInt(x, 10, 64); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func (s *service) resultRoutes() {
	a := s.a
	a.Member("POST /app/tasks/{id}/result", "editor", func(c *ctx) error {
		body := clean(c.F("body"), 20000)
		learnt := lines(clean(c.F("learnt"), 6000))
		used := idsOf(c.R.PostForm["used"])
		met := map[int]bool{}
		for _, i := range idsOf(c.R.PostForm["met"]) {
			met[int(i)] = true
		}
		msg := "Sent. It waits for a check."
		err := s.do(c, s.goalOfTask(c.ID("id")), func(x *act) error {
			t, err := x.task(c.ID("id"))
			if err != nil {
				return err
			}
			if c.F("proof") != "" && c.F("proof") != platform.Hash(t.S("proof"))[:16] {
				return userErr("“Done when” was changed while you were writing. Nothing was saved. Copy your text, look at the new points and send it again.")
			}
			cs := []Check{}
			for i, l := range lines(t.S("proof")) {
				cs = append(cs, Check{l, met[i], line(c.F(fmt.Sprintf("how_%d", i)), 1000)})
			}
			ok, err := x.deliver(t, body, cs, learnt, used)
			if ok {
				msg = "Done. The task left the list."
			}
			return err
		})
		if err != nil {
			return err
		}
		return c.Go("/app/tasks/"+c.R.PathValue("id"), msg)
	})
	a.Member("POST /app/results/{id}/accept", "editor", func(c *ctx) error {
		note := clean(c.F("note"), 2000) // reads the form, so it has to come first
		keep := idsOf(c.R.PostForm["keep"])
		return s.result(c, "Accepted. The task is done.", func(x *act, r, t Row) error {
			if err := x.mayCheck(r); err != nil {
				return err
			}
			if !allMet(checksOf(r.S("checks"))) && note == "" {
				return userErr("Not every point of “done when” is met. Send it back, or write why it is good enough.")
			}
			// only facts that were ticked are kept
			if err := x.Run("UPDATE facts SET status='gone' WHERE result_id=? AND status='held' AND id NOT IN ("+marks(len(keep))+")", append([]any{r.I("id")}, anys(keep)...)...); err != nil {
				return err
			}
			return x.accept(t, r, note, 0)
		})
	})
	a.Member("POST /app/results/{id}/return", "editor", func(c *ctx) error {
		note := clean(c.F("note"), 2000)
		if note == "" {
			return userErr("Say what is missing. Whoever continues needs it.")
		}
		return s.result(c, "Sent back with your remark.", func(x *act, r, t Row) error {
			if err := x.mayCheck(r); err != nil {
				return err
			}
			if err := x.Run("UPDATE results SET status='returned',note=?,checked_by=?,checked_at=? WHERE id=?", note, x.uid, s.now(), r.I("id")); err != nil {
				return err
			}
			if err := x.Run("UPDATE facts SET status='gone' WHERE result_id=? AND status='held'", r.I("id")); err != nil {
				return err
			}
			if err := x.Run("UPDATE doubts SET status='again',user_id=? WHERE task_id=? AND status='open'", x.uid, t.I("id")); err != nil {
				return err
			}
			to := open
			if t.I("assignee") > 0 {
				to = working
				x.notify(t.I("assignee"), "#"+t.S("n")+" “"+short(t.S("title"))+"” came back with a remark", fmt.Sprintf("/app/tasks/%d", t.I("id")))
			}
			return x.move(t, to, "sent back", note, nil)
		})
	})
	a.Member("POST /app/results/{id}/edit", "editor", func(c *ctx) error {
		return s.result(c, "It is yours. The text waits in the form below.", func(x *act, r, t Row) error {
			if r.I("user_id") != 0 && r.I("user_id") != x.uid {
				return userErr("This is the result of a colleague. Send it back with a remark, or accept it.")
			}
			if err := x.Run("UPDATE results SET status='taken',checked_by=?,checked_at=? WHERE id=?", x.uid, s.now(), r.I("id")); err != nil {
				return err
			}
			if err := x.Run("UPDATE facts SET status='gone' WHERE result_id=? AND status='held'", r.I("id")); err != nil {
				return err
			}
			if err := x.Run("UPDATE doubts SET status='again',user_id=? WHERE task_id=? AND status='open'", x.uid, t.I("id")); err != nil {
				return err
			}
			return x.move(t, working, "took the draft over", "", Row{"assignee": x.uid})
		})
	})
	a.Member("POST /app/tasks/{id}/again", "editor", func(c *ctx) error {
		return s.on(c, "Back on the list. The old result stays readable.", func(x *act, t Row) error {
			if t.S("status") != done {
				return userErr("Only a finished task can be done again.")
			}
			return x.redo(t, clean(c.F("note"), 1000))
		})
	})
}

func marks(n int) string {
	s := "0"
	for range n {
		s += ",?"
	}
	return s
}

func anys(ids []int64) []any {
	out := []any{}
	for _, i := range ids {
		out = append(out, i)
	}
	return out
}

// result changes a result that waits for a check.
func (s *service) result(c *ctx, msg string, fn func(*act, Row, Row) error) error {
	id := c.ID("id")
	goal, task := s.a.DB.Int("SELECT goal_id FROM results WHERE id=?", id), int64(0)
	err := s.do(c, goal, func(x *act) error {
		if closed(x.g) {
			return isClosed
		}
		r, err := x.One("SELECT * FROM results WHERE id=?", id)
		if err != nil {
			return err
		}
		t, err := x.task(r.I("task_id"))
		if err != nil {
			return err
		}
		task = t.I("id")
		if r.S("status") != "sent" || t.S("status") != checking {
			return userErr("Somebody has already decided about this result.")
		}
		return fn(x, r, t)
	})
	if err != nil {
		return err
	}
	return c.Go(fmt.Sprintf("/app/tasks/%d", task), msg)
}

func (a *act) mayCheck(r Row) error {
	if a.g.S("check_by") == "other" && r.I("user_id") == a.uid {
		return userErr("In this goal somebody else checks a result, not the person who wrote it.")
	}
	return nil
}

// deliver takes the result of a person. When the goal allows it and every point is met, the task is done at once.
func (a *act) deliver(t Row, body string, cs []Check, learnt []string, used []int64) (bool, error) {
	switch {
	case closed(a.g):
		return false, isClosed
	case body == "":
		return false, userErr("Write down the result. A task is not done without one.")
	case t.S("status") == open:
		if err := a.take(t, ""); err != nil {
			return false, err
		}
		t["status"], t["assignee"] = working, a.uid
	case t.S("status") != working || t.I("assignee") != a.uid:
		return false, userErr("This task is not yours at the moment. Take it first. Your text was not saved, so copy it.")
	}
	b, err := json.Marshal(cs)
	if err != nil {
		return false, err
	}
	id, err := a.Insert("results", Row{"goal_id": a.g.I("id"), "task_id": t.I("id"), "user_id": a.uid, "body": body, "checks": string(b), "created_at": a.s.now()})
	if err != nil {
		return false, err
	}
	for i, f := range learnt {
		if i >= 20 {
			break
		}
		if err := a.learn(t.I("id"), id, line(f, 500)); err != nil {
			return false, err
		}
	}
	if err := a.uses(t, id, used); err != nil {
		return false, err
	}
	if err := a.move(t, checking, "sent a result", "", nil); err != nil {
		return false, err
	}
	t["status"] = checking
	if a.g.S("check_by") == "self" && allMet(cs) {
		return true, a.accept(t, Row{"id": id, "ideas": "[]", "user_id": a.uid}, "", 0)
	}
	a.notify(a.g.I("user_id"), "#"+t.S("n")+" “"+short(t.S("title"))+"” has a result to check", fmt.Sprintf("/app/tasks/%d", t.I("id")))
	return false, nil
}

// learn keeps a fact back until its result is accepted.
func (a *act) learn(task, result int64, text string) error {
	if text == "" {
		return nil
	}
	_, err := a.Insert("facts", Row{"goal_id": a.g.I("id"), "task_id": task, "result_id": result, "user_id": a.uid, "text": text, "status": "held", "created_at": a.s.now()})
	return err
}

// uses remembers which facts a result was built on. A fact that was corrected in the meantime raises a doubt at once.
func (a *act) uses(t Row, result int64, ids []int64) error {
	for _, f := range ids {
		r, err := a.One("SELECT * FROM facts WHERE id=? AND goal_id=? AND status IN ('current','corrected','withdrawn')", f, a.g.I("id"))
		if err != nil {
			return err
		}
		if r == nil {
			continue
		}
		if err := a.Run("INSERT OR IGNORE INTO fact_uses(fact_id,task_id,result_id) VALUES(?,?,?)", f, t.I("id"), result); err != nil {
			return err
		}
		if r.S("status") != "current" {
			if err := a.doubt(t.I("id"), f, "The fact was corrected while this result was being written."); err != nil {
				return err
			}
		}
	}
	return nil
}

// accept finishes a task: its facts become known and its ideas become proposals or tasks.
func (a *act) accept(t, r Row, note string, unread int64) error {
	n := a.Int("SELECT COALESCE(MAX(done_n),0)+1 FROM tasks WHERE goal_id=?", a.g.I("id"))
	if err := a.Run("UPDATE results SET status='accepted',note=?,checked_by=?,checked_at=?,unread=? WHERE id=?", note, a.uid, a.s.now(), unread, r.I("id")); err != nil {
		return err
	}
	if err := a.Run("UPDATE facts SET status='current' WHERE result_id=? AND status='held'", r.I("id")); err != nil {
		return err
	}
	what := "finished"
	if unread == 1 {
		what = "finished by the model, not read by a person yet"
	}
	if err := a.move(t, done, what, note, Row{"done_n": n, "done_at": a.s.now(), "job_id": 0, "place": 0, "place_why": "", "place_by": 0}); err != nil {
		return err
	}
	t["status"] = done
	if ideas := ideasOf(r.S("ideas")); len(ideas) > 0 {
		out, err := a.enter(ideas, t)
		if err != nil {
			return err
		}
		if err := a.log(t.I("id"), "ideas from the result", "", "", sayOutcomes(out)); err != nil {
			return err
		}
	} else if r.I("user_id") > 0 && a.g.S("model") == "steady" && a.active() {
		// the result of a person: ask the model once what follows from it
		return a.queue("next", t)
	}
	return nil
}

// redo puts a finished task back on the list.
func (a *act) redo(t Row, note string) error {
	if err := a.Run("UPDATE results SET status='old' WHERE task_id=? AND status='accepted'", t.I("id")); err != nil {
		return err
	}
	if err := a.Run("UPDATE doubts SET status='again',user_id=? WHERE task_id=? AND status='open'", a.uid, t.I("id")); err != nil {
		return err
	}
	return a.move(t, open, "to be done again", note, Row{"done_n": 0, "done_at": 0, "assignee": 0, "hold": 0, "tries": 0})
}

// doubt marks a task whose result was built on a fact that is no longer true.
func (a *act) doubt(task, fact int64, note string) error {
	n, err := a.Changed("INSERT INTO doubts(goal_id,task_id,fact_id,note,created_at) VALUES(?,?,?,?,?) ON CONFLICT(task_id,fact_id) DO UPDATE SET status='open',note=excluded.note,created_at=excluded.created_at WHERE status<>'open'", a.g.I("id"), task, fact, note, a.s.now())
	if err != nil || n == 0 {
		return err
	}
	return a.log(task, "in doubt", "", "", note)
}

// spread marks everything that was built on a fact, directly or through facts learnt from doubtful results.
func (a *act) spread(fact int64, note string) (int, error) {
	seenF, seenT, q := map[int64]bool{fact: true}, map[int64]bool{}, []int64{fact}
	for len(q) > 0 {
		f := q[0]
		q = q[1:]
		ts, err := a.All("SELECT DISTINCT u.task_id AS id FROM fact_uses u JOIN results r ON r.id=u.result_id WHERE u.fact_id=? AND r.status IN ('accepted','sent')", f)
		if err != nil {
			return 0, err
		}
		for _, t := range ts {
			id := t.I("id")
			if seenT[id] {
				continue
			}
			seenT[id] = true
			if err := a.doubt(id, f, note); err != nil {
				return 0, err
			}
			fs, err := a.All("SELECT id FROM facts WHERE task_id=? AND status IN ('current','held')", id)
			if err != nil {
				return 0, err
			}
			for _, x := range fs {
				if !seenF[x.I("id")] {
					seenF[x.I("id")] = true
					q = append(q, x.I("id"))
					if err := a.Run("UPDATE facts SET doubt=1 WHERE id=?", x.I("id")); err != nil {
						return 0, err
					}
				}
			}
		}
	}
	return len(seenT), nil
}

func (s *service) factRoutes() {
	a := s.a
	a.Member("GET /app/goals/{id}/facts", "viewer", func(c *ctx) error {
		g, err := goalOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		fs, err := a.DB.All("SELECT f.*,t.n,t.title,(SELECT COUNT(DISTINCT u.task_id) FROM fact_uses u WHERE u.fact_id=f.id) AS used,o.text AS old_text FROM facts f LEFT JOIN tasks t ON t.id=f.task_id LEFT JOIN facts o ON o.id=f.old_id WHERE f.goal_id=? AND f.status='current' ORDER BY f.id DESC LIMIT 500", g.I("id"))
		if err != nil {
			return err
		}
		ds, err := a.DB.All("SELECT d.*,f.text,(SELECT text FROM facts x WHERE x.old_id=f.id) AS now_text,t.n,t.title,t.status AS tstatus FROM doubts d JOIN facts f ON f.id=d.fact_id JOIN tasks t ON t.id=d.task_id WHERE d.goal_id=? AND d.status='open' ORDER BY d.id LIMIT 300", g.I("id"))
		if err != nil {
			return err
		}
		old, err := a.DB.All("SELECT f.*,t.n FROM facts f LEFT JOIN tasks t ON t.id=f.task_id WHERE f.goal_id=? AND f.status IN ('corrected','withdrawn') ORDER BY f.id DESC LIMIT 100", g.I("id"))
		if err != nil {
			return err
		}
		return s.page(c, "facts", g, "facts", Row{"Facts": fs, "DoubtRows": ds, "Old": old, "Names": s.names(c.WSID())})
	})
	a.Member("POST /app/goals/{id}/facts", "editor", func(c *ctx) error {
		text := line(c.F("text"), 500)
		if text == "" {
			return userErr("Write the fact.")
		}
		return s.back(c, "Kept. Later tasks get it.", s.do(c, c.ID("id"), func(x *act) error {
			if closed(x.g) {
				return isClosed
			}
			if x.Int("SELECT COUNT(*) FROM facts WHERE goal_id=? AND status='current' AND text=?", x.g.I("id"), text) > 0 {
				return userErr("This fact is already there.")
			}
			_, err := x.Insert("facts", Row{"goal_id": x.g.I("id"), "user_id": x.uid, "text": text, "created_at": s.now()})
			return err
		}))
	})
	fact := func(c *ctx, fn func(*act, Row) error) error {
		id := c.ID("id")
		return s.do(c, a.DB.Int("SELECT goal_id FROM facts WHERE id=?", id), func(x *act) error {
			if closed(x.g) {
				return isClosed
			}
			f, err := x.One("SELECT * FROM facts WHERE id=?", id)
			if err != nil {
				return err
			}
			if f.S("status") != "current" {
				return userErr("This fact has already been corrected.")
			}
			return fn(x, f)
		})
	}
	a.Member("POST /app/facts/{id}/correct", "editor", func(c *ctx) error {
		text, why, n := line(c.F("text"), 500), line(c.F("why"), 500), 0
		gone := c.F("gone") == "1"
		goal := a.DB.Int("SELECT goal_id FROM facts WHERE id=?", c.ID("id"))
		err := fact(c, func(x *act, f Row) error {
			switch {
			case why == "":
				return userErr("Say how you know. The people who used the old fact will want to see it.")
			case !gone && (text == "" || text == f.S("text")):
				return userErr("Write what is true instead, or withdraw the fact.")
			}
			status, note := "corrected", "“"+f.S("text")+"” is now “"+text+"”. "+why
			if gone {
				status, note = "withdrawn", "“"+f.S("text")+"” was withdrawn. "+why
			}
			if err := x.Run("UPDATE facts SET status=?,why=? WHERE id=?", status, why, f.I("id")); err != nil {
				return err
			}
			if !gone {
				if _, err := x.Insert("facts", Row{"goal_id": f.I("goal_id"), "task_id": f.I("task_id"), "user_id": x.uid, "text": text, "old_id": f.I("id"), "why": why, "created_at": s.now()}); err != nil {
					return err
				}
			}
			if err := x.log(f.I("task_id"), status+" a fact", "", "", note); err != nil {
				return err
			}
			var err error
			n, err = x.spread(f.I("id"), note)
			if n > 0 {
				x.notify(x.g.I("user_id"), plural(int64(n), "result")+" in doubt after a fact was corrected", fmt.Sprintf("/app/goals/%d/facts", x.g.I("id")))
			}
			return err
		})
		if err != nil {
			return err
		}
		msg := "Corrected. No result was built on it."
		if n > 0 {
			msg = "Corrected. " + plural(int64(n), "result") + " built on it are marked as doubtful."
			if n == 1 {
				msg = "Corrected. 1 result built on it is marked as doubtful."
			}
		}
		return c.Go(fmt.Sprintf("/app/goals/%d/facts", goal), msg)
	})
	a.Member("POST /app/doubts/{id}/{answer}", "editor", func(c *ctx) error {
		how, note := c.R.PathValue("answer"), clean(c.F("note"), 1000)
		if how != "stands" && how != "again" {
			return platform.ErrNotFound
		}
		d, err := a.DB.One("SELECT * FROM doubts WHERE id=?", c.ID("id"))
		if err != nil {
			return err
		}
		if d == nil {
			return platform.ErrNotFound
		}
		return s.back(c, map[string]string{"stands": "The result stands.", "again": "Back on the list."}[how], s.do(c, d.I("goal_id"), func(x *act) error {
			if closed(x.g) {
				return isClosed
			}
			if d, err = x.One("SELECT * FROM doubts WHERE id=? AND status='open'", d.I("id")); err != nil {
				return err
			}
			if d == nil {
				return userErr("Somebody has already decided about this.")
			}
			t, err := x.task(d.I("task_id"))
			if err != nil {
				return err
			}
			if how == "again" {
				if t.S("status") == done {
					return x.redo(t, note)
				}
				return userErr("This task is not finished. Send its result back instead.")
			}
			if note == "" {
				return userErr("Write why the result still stands.")
			}
			if err := x.Run("UPDATE doubts SET status='stands',note=note||' '||?,user_id=? WHERE id=?", note, x.uid, d.I("id")); err != nil {
				return err
			}
			if x.Int("SELECT COUNT(*) FROM doubts WHERE task_id=? AND status='open'", t.I("id")) == 0 {
				if err := x.Run("UPDATE facts SET doubt=0 WHERE task_id=?", t.I("id")); err != nil {
					return err
				}
			}
			return x.log(t.I("id"), "still stands", "", "", note)
		}))
	})
}
