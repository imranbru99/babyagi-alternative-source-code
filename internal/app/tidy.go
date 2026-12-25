package app

import (
	"fmt"
	"slices"
	"strings"
)

// Hint is one suggestion of the tidy-up. Nothing happens until a person says yes.
type Hint struct {
	Key, Do    string // merge, drop, postpone, free
	Task, Into Row
	Why        string
	Until      string
}

// hints looks for tasks that may be merged, dropped or postponed.
func (s *service) hints(g Row) ([]Hint, error) {
	b, err := s.board(s.a.DB, g)
	if err != nil {
		return nil, err
	}
	kept := map[string]bool{}
	ks, err := s.a.DB.All("SELECT k FROM tidy_kept WHERE goal_id=? AND until>?", g.I("id"), s.now())
	if err != nil {
		return nil, err
	}
	for _, k := range ks {
		kept[k.S("k")] = true
	}
	out, gone := []Hint{}, map[int64]bool{}
	add := func(h Hint) {
		if !kept[h.Key] && !gone[h.Task.I("id")] && len(out) < 60 {
			gone[h.Task.I("id")] = true
			out = append(out, h)
		}
	}
	ids, ps := []int64{}, map[int64]Print{}
	for _, t := range b.Tasks {
		if st := t.S("status"); isOpen(st) || st == proposed || st == postponed {
			ids = append(ids, t.I("id"))
			ps[t.I("id")] = print3(t.S("title"))
		}
	}
	for _, c := range Couples(ids, ps) {
		keep, away := b.By[c.A], b.By[c.B]
		if st := away.S("status"); st == working || st == checking {
			keep, away = away, keep
		}
		if st := away.S("status"); st == working || st == checking || gone[keep.I("id")] {
			continue
		}
		add(Hint{Key: fmt.Sprintf("m%d-%d", c.A, c.B), Do: "merge", Task: away, Into: keep, Why: fmt.Sprintf("The titles are %d%% alike.", c.Score)})
	}
	for _, r := range b.Ranked {
		if len(r.Stuck) > 0 && r.Status == open {
			add(Hint{Key: fmt.Sprintf("s%d", r.ID), Do: "drop", Task: b.By[r.ID], Why: "It needs " + b.numbers(r.Stuck) + ", which will not be done."})
		}
	}
	now := s.now()
	for _, r := range b.Ranked {
		t := b.By[r.ID]
		idle := (now - t.I("touched_at")) / 86400
		if r.Status != open || r.Place > 0 || t.S("due") != "" || r.Parts[2].Of > 0 {
			continue // somebody or something needs it
		}
		if idle >= 21 && t.I("value") <= 2 {
			add(Hint{Key: fmt.Sprintf("d%d", r.ID), Do: "drop", Task: t, Why: fmt.Sprintf("Value %d of 5, nothing waits for it, and nobody has touched it for %d days.", t.I("value"), idle)})
		}
	}
	// a long list hides the next step: suggest to put away the end of it
	if n := int64(len(b.Ranked)); n > 8 && 10*n >= 8*g.I("max_open") {
		today := dayOf(now, zone(g.S("tz")))
		for i := len(b.Ranked) - 1; i >= 0 && len(b.Ranked)-i <= 3; i-- {
			r := b.Ranked[i]
			t := b.By[r.ID]
			if r.Status == open && r.Place == 0 && t.S("due") == "" && r.Parts[2].Of == 0 && t.I("value") <= 3 {
				add(Hint{Key: fmt.Sprintf("p%d", r.ID), Do: "postpone", Task: t, Until: addDays(today, 14), Why: fmt.Sprintf("The list is nearly full (%d of %d). This task is at place %d and nothing waits for it.", n, g.I("max_open"), r.Rank)})
			}
		}
	}
	return out, nil
}

// merge folds one task into another and moves everything that hangs on it.
func (a *act) merge(away, keep Row) error {
	if away.I("id") == keep.I("id") {
		return userErr("Choose two different tasks.")
	}
	if s := away.S("status"); s != open && s != proposed && s != postponed {
		return userErr("#" + away.S("n") + " has been started or is finished. Merge the other way round, or drop one of them.")
	}
	if s := keep.S("status"); !isOpen(s) && s != proposed && s != postponed {
		return userErr("#" + keep.S("n") + " is not open any more.")
	}
	all, err := needsOf(a, a.g.I("id"))
	if err != nil {
		return err
	}
	from, to := away.I("id"), keep.I("id")
	if err := a.Run("DELETE FROM needs WHERE task_id=?1 OR need_id=?1", from); err != nil {
		return err
	}
	for _, n := range all[from] {
		if n != to {
			if err := a.need(to, []int64{n}); err != nil {
				return err
			}
		}
	}
	for t, ns := range all {
		if t != to && t != from && slices.Contains(ns, from) {
			if err := a.need(t, []int64{to}); err != nil {
				return err
			}
		}
	}
	why, proof := keep.S("why"), lines(keep.S("proof"))
	if !strings.Contains(why, away.S("why")) {
		why = clean(why+" Also, from #"+away.S("n")+": "+away.S("why"), 1000)
	}
	set := Row{"why": why, "value": max(keep.I("value"), away.I("value"))}
	if d := away.S("due"); d != "" && (keep.S("due") == "" || d < keep.S("due")) {
		set["due"] = d
	}
	if keep.S("status") != checking {
		for _, p := range lines(away.S("proof")) {
			if !slices.Contains(proof, p) && len(proof) < 8 {
				proof = append(proof, p)
			}
		}
		set["proof"] = strings.Join(proof, "\n")
	}
	if err := a.set(to, set); err != nil {
		return err
	}
	if err := a.log(to, "took in #"+away.S("n"), "", "", away.S("title")); err != nil {
		return err
	}
	return a.move(away, merged, "merged into #"+keep.S("n"), "", Row{"merged_into": to, "assignee": 0, "job_id": 0, "place": 0})
}

func (s *service) tidyRoutes() {
	a := s.a
	a.Member("GET /app/goals/{id}/tidy", "viewer", func(c *ctx) error {
		g, err := goalOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		hs := []Hint{}
		if !closed(g) {
			if hs, err = s.hints(g); err != nil {
				return err
			}
		}
		return s.page(c, "tidy", g, "tidy", Row{"Hints": hs, "Day": addDays(dayOf(s.now(), zone(g.S("tz"))), 14)})
	})
	a.Member("POST /app/goals/{id}/tidy", "editor", func(c *ctx) error {
		id, do, key := c.ID("id"), c.F("do"), c.F("key")
		task, into, why := (Row{"n": c.F("task")}).I("n"), (Row{"n": c.F("into")}).I("n"), line(c.F("reason"), 500)
		return s.back(c, map[string]string{"merge": "Merged.", "drop": "Dropped.", "postpone": "Postponed.", "keep": "Left as it is. This is not suggested again for 30 days."}[do], s.do(c, id, func(x *act) error {
			if closed(x.g) {
				return isClosed
			}
			if do == "keep" {
				if key == "" || len(key) > 60 {
					return userErr("Nothing was chosen.")
				}
				return x.Run("INSERT INTO tidy_kept(goal_id,k,user_id,until) VALUES(?,?,?,?) ON CONFLICT(goal_id,k) DO UPDATE SET until=excluded.until", id, key, x.uid, s.now()+30*86400)
			}
			t, err := x.task(task)
			if err != nil {
				return err
			}
			switch do {
			case "merge":
				k, err := x.task(into)
				if err != nil {
					return err
				}
				return x.merge(t, k)
			case "drop":
				if why == "" {
					return userErr("Say why it is dropped.")
				}
				return x.drop(t, why)
			case "postpone":
				return x.postpone(t, c.F("until"), why)
			}
			return userErr("Choose what to do.")
		}))
	})
}
