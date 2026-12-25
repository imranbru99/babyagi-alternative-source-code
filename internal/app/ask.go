package app

import "github.com/imranbru99/babyagi-alternative-source-code/internal/platform"

// askRoutes lets people send single requests to the model.
func (s *service) askRoutes() {
	a := s.a
	const none = platform.UserError("No language model is connected. A manager can add one under Settings. Everything else works without it.")
	a.Member("POST /app/tasks/{id}/ask", "editor", func(c *ctx) error {
		if !s.model(c.WSID()).Ready() {
			return none
		}
		return s.on(c, "The model works on it. You can go on in the meantime.", func(x *act, t Row) error {
			if t.S("status") == done {
				return x.queue("next", t)
			}
			if t.S("status") == working && t.I("assignee") == x.uid && t.I("job_id") == 0 {
				t["status"] = open // giving your own task to the model
				if err := x.set(t.I("id"), Row{"assignee": 0, "status": open}); err != nil {
					return err
				}
				t["status"] = working
				return x.queue("work", t)
			}
			if t.S("status") != open {
				return userErr("This task is not free any more.")
			}
			b, err := s.board(x, x.g)
			if err != nil {
				return err
			}
			for _, r := range b.Ranked {
				if r.ID == t.I("id") && r.Blocked {
					return userErr("This task waits for " + b.numbers(append(r.Waits, r.Stuck...)) + ".")
				}
			}
			return x.queue("work", t)
		})
	})
	a.Member("POST /app/goals/{id}/ask", "editor", func(c *ctx) error {
		if !s.model(c.WSID()).Ready() {
			return none
		}
		return s.back(c, "Asked. Proposals appear on the list.", s.do(c, c.ID("id"), func(x *act) error { return x.queue("plan", nil) }))
	})
	a.Member("POST /app/results/{id}/read", "editor", func(c *ctx) error {
		id := c.ID("id")
		goal := a.DB.Int("SELECT goal_id FROM results WHERE id=?", id)
		return s.back(c, "Marked as read by you.", s.do(c, goal, func(x *act) error {
			n, err := x.Changed("UPDATE results SET unread=0,checked_by=? WHERE id=? AND unread=1", x.uid, id)
			if err != nil || n == 0 {
				return err
			}
			return x.log(x.Int("SELECT task_id FROM results WHERE id=?", id), "read by a person", "", "", "")
		}))
	})
}
