package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// body reads a JSON object. Lists of texts become lines.
func body(c *ctx) (func(string) string, map[string]any, error) {
	in := map[string]any{}
	if json.NewDecoder(c.R.Body).Decode(&in) != nil {
		return nil, nil, userErr("Send a JSON object.")
	}
	return func(k string) string {
		if l, ok := in[k].([]any); ok {
			out := []string{}
			for _, x := range l {
				out = append(out, text(x, 2000))
			}
			return strings.Join(out, "\n")
		}
		return strings.TrimSpace(Row{"v": in[k]}.S("v"))
	}, in, nil
}

func apiTask(b *board, t Row, r *Ranked, names map[int64]string) Row {
	o := Row{"id": t.I("id"), "number": t.I("n"), "title": t.S("title"), "why": t.S("why"), "caused_by": cause(t, b.By, names), "done_when": lines(t.S("proof")), "needs": t.S("material"), "status": t.S("status"), "value": t.I("value"), "effort": t.I("effort"), "due": t.S("due"), "who": names[t.I("assignee")], "generation": t.I("depth"), "after": []int64{}}
	after := []int64{}
	for _, n := range b.Needs[t.I("id")] {
		after = append(after, b.By[n].I("n"))
	}
	o["after"] = after
	if p := b.By[t.I("cause_task")]; p != nil {
		o["caused_by_number"] = p.I("n")
	}
	if t.S("reason") != "" {
		o["reason"] = t.S("reason")
	}
	if r != nil {
		parts := Row{}
		for _, p := range r.Parts {
			parts[p.Name] = p.Sum
		}
		o["place"], o["calculated_place"], o["score"], o["score_parts"], o["blocked"] = r.Rank, r.Calculated, r.Score, parts, r.Blocked
		if t.I("place") > 0 {
			o["place_reason"] = t.S("place_why")
		}
	}
	return o
}

func apiGoal(g Row) Row {
	o := Row{"id": g.I("id"), "title": g.S("title"), "outcome": g.S("outcome"), "status": g.S("status"), "paused_because": g.S("halt"), "ends_on": g.S("ends_on"), "max_open": g.I("max_open"), "max_generation": g.I("max_depth"), "model_requests": Row{"used": g.I("used_requests"), "of": g.I("max_requests")}}
	if g.S("measure") != "" {
		o["measure"] = Row{"name": g.S("measure"), "start": g["m_from"], "target": g["m_to"], "now": g["m_now"]}
	}
	return o
}

func (s *service) apiRoutes() {
	a := s.a
	a.API("GET /api/v1/goals", "viewer", func(c *ctx) error {
		gs, err := a.DB.All("SELECT g.* FROM goals g WHERE g.workspace_id=? AND "+seen+" ORDER BY g.id DESC LIMIT 200", append([]any{c.WSID()}, seenArgs(c)...)...)
		if err != nil {
			return err
		}
		out := []Row{}
		for _, g := range gs {
			out = append(out, apiGoal(g))
		}
		return c.JSON(200, Row{"data": out})
	})
	a.API("GET /api/v1/goals/{id}", "viewer", func(c *ctx) error {
		g, err := goalOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		b, err := s.board(a.DB, g)
		if err != nil {
			return err
		}
		names, list, rest := s.names(c.WSID()), []Row{}, []Row{}
		for i, r := range b.Ranked {
			list = append(list, apiTask(b, b.By[r.ID], &b.Ranked[i], names))
		}
		for _, t := range b.Tasks {
			if !isOpen(t.S("status")) && (c.F("all") == "1" || t.S("status") == proposed) {
				rest = append(rest, apiTask(b, t, nil, names))
			}
		}
		f := s.forecast(g, int64(len(b.Ranked)))
		o := apiGoal(g)
		o["list"], o["other"], o["forecast"] = list, rest, Row{"from": f.From, "to": f.To, "says": f.Say}
		return c.JSON(200, o)
	})
	a.API("POST /api/v1/goals", "editor", func(c *ctx) error {
		get, _, err := body(c)
		if err != nil {
			return err
		}
		f := url.Values{"max_open": {"20"}, "max_depth": {"4"}, "max_requests": {"40"}, "auto_max": {"2"}, "stop_dry": {"0"}, "w_value": {"4"}, "w_effort": {"2"}, "w_waiting": {"3"}, "w_date": {"3"}, "model": {"ask"}, "closing": {"person"}, "intake": {"ask"}, "new_doer": {"both"}, "check_by": {"self"}, "stop_measure": {"1"}, "tz": {zoneName(c.User.S("timezone"))}}
		for from, to := range map[string]string{"title": "title", "outcome": "outcome", "background": "background", "measure": "measure", "start": "m_from", "target": "m_to", "ends_on": "ends_on", "max_open": "max_open", "time_zone": "tz"} {
			if v := get(from); v != "" {
				f.Set(to, v)
			}
		}
		c.R.Form, c.R.PostForm = f, f
		id, err := s.create(c)
		if err != nil {
			return err
		}
		return c.JSON(201, Row{"id": id, "status": "active"})
	})
	a.API("POST /api/v1/goals/{id}/tasks", "editor", func(c *ctx) error {
		get, in, err := body(c)
		if err != nil {
			return err
		}
		if _, err := goalOf(a.DB, c, c.ID("id")); err != nil {
			return err
		}
		t, err := readTask(func(k string) string {
			if k == "proof" {
				k = "done_when"
			} else if k == "material" {
				k = "needs"
			}
			return get(k)
		})
		if err != nil {
			return err
		}
		because := int64(0)
		if n := whole(in["because"], 0); n > 0 {
			if because = a.DB.Int("SELECT id FROM tasks WHERE goal_id=? AND n=?", c.ID("id"), n); because == 0 {
				return userErr(fmt.Sprintf("There is no task #%d in this goal.", n))
			}
		}
		any, _ := in["anyway"].(bool)
		id, msg, err := s.add(c, c.ID("id"), t, get("after"), because, any)
		if tw := (twinError{}); errors.As(err, &tw) {
			return c.JSON(409, Row{"error": tw.Error() + " Send “anyway”: true to add it all the same.", "looks_like": tw.n, "alike": tw.score})
		}
		if err != nil {
			return err
		}
		n, err := a.DB.One("SELECT n,status FROM tasks WHERE id=?", id)
		if err != nil {
			return err
		}
		return c.JSON(201, Row{"id": id, "number": n.I("n"), "status": n.S("status"), "message": msg})
	})
	a.API("GET /api/v1/tasks/{id}", "viewer", func(c *ctx) error {
		g, t, err := s.taskAnd(c, c.ID("id"))
		if err != nil {
			return err
		}
		b, err := s.board(a.DB, g)
		if err != nil {
			return err
		}
		var rk *Ranked
		for i := range b.Ranked {
			if b.Ranked[i].ID == t.I("id") {
				rk = &b.Ranked[i]
			}
		}
		names := s.names(c.WSID())
		o := apiTask(b, t, rk, names)
		rs, err := a.DB.All("SELECT * FROM results WHERE task_id=? ORDER BY id", t.I("id"))
		if err != nil {
			return err
		}
		out := []Row{}
		for _, r := range rs {
			by := names[r.I("user_id")]
			if r.I("user_id") == 0 {
				by = "model"
			}
			out = append(out, Row{"id": r.I("id"), "by": by, "status": r.S("status"), "result": r.S("body"), "done_when": checksOf(r.S("checks")), "remark": r.S("note"), "created_at": r.I("created_at")})
		}
		o["results"], o["goal"] = out, g.I("id")
		return c.JSON(200, o)
	})
	a.API("POST /api/v1/tasks/{id}/result", "editor", func(c *ctx) error {
		get, in, err := body(c)
		if err != nil {
			return err
		}
		ok := false
		err = s.do(c, s.goalOfTask(c.ID("id")), func(x *act) error {
			t, err := x.task(c.ID("id"))
			if err != nil {
				return err
			}
			cs := []Check{}
			given := many(in["done_when"])
			for i, l := range lines(t.S("proof")) {
				k := Check{Line: l}
				if i < len(given) {
					if m, isMap := given[i].(map[string]any); isMap {
						k.Met, _ = m["met"].(bool)
						k.How = line(text(m["how"], 1000), 1000)
					}
				}
				cs = append(cs, k)
			}
			ok, err = x.deliver(t, clean(get("result"), 20000), cs, lines(clean(get("facts"), 6000)), nil)
			return err
		})
		if err != nil {
			return err
		}
		st := checking
		if ok {
			st = done
		}
		return c.JSON(200, Row{"status": st})
	})
}
