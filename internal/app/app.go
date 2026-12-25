// Package app contains the product modules.
package app

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/imranbru99/babyagi-alternative-source-code/internal/agent"
	"github.com/imranbru99/babyagi-alternative-source-code/internal/platform"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
)

func userErr(s string) error { return platform.UserError(s) }

const schema = `
CREATE TABLE IF NOT EXISTS goals(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, title TEXT NOT NULL, outcome TEXT NOT NULL, background TEXT NOT NULL DEFAULT '',
 measure TEXT NOT NULL DEFAULT '', m_from REAL NOT NULL DEFAULT 0, m_to REAL NOT NULL DEFAULT 0, m_now REAL NOT NULL DEFAULT 0,
 status TEXT NOT NULL DEFAULT 'active', halt TEXT NOT NULL DEFAULT '', verdict TEXT NOT NULL DEFAULT '', private INTEGER NOT NULL DEFAULT 0, tz TEXT NOT NULL DEFAULT 'UTC', ends_on TEXT NOT NULL DEFAULT '',
 max_open INTEGER NOT NULL DEFAULT 20, max_depth INTEGER NOT NULL DEFAULT 4, max_requests INTEGER NOT NULL DEFAULT 40, used_requests INTEGER NOT NULL DEFAULT 0,
 model TEXT NOT NULL DEFAULT 'ask', closing TEXT NOT NULL DEFAULT 'person', intake TEXT NOT NULL DEFAULT 'ask', auto_max INTEGER NOT NULL DEFAULT 2, new_doer TEXT NOT NULL DEFAULT 'both', check_by TEXT NOT NULL DEFAULT 'self',
 stop_dry INTEGER NOT NULL DEFAULT 0, stop_measure INTEGER NOT NULL DEFAULT 1, dry_from INTEGER NOT NULL DEFAULT 0,
 w_value INTEGER NOT NULL DEFAULT 4, w_effort INTEGER NOT NULL DEFAULT 2, w_waiting INTEGER NOT NULL DEFAULT 3, w_date INTEGER NOT NULL DEFAULT 3,
 recipe_id INTEGER NOT NULL DEFAULT 0, rev INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL, closed_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_goals ON goals(workspace_id,status);
CREATE TABLE IF NOT EXISTS goal_people(goal_id INTEGER NOT NULL REFERENCES goals(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, PRIMARY KEY(goal_id,user_id));
CREATE TABLE IF NOT EXISTS tasks(id INTEGER PRIMARY KEY AUTOINCREMENT, goal_id INTEGER NOT NULL REFERENCES goals(id) ON DELETE CASCADE, n INTEGER NOT NULL, title TEXT NOT NULL, why TEXT NOT NULL, proof TEXT NOT NULL, material TEXT NOT NULL DEFAULT '',
 cause TEXT NOT NULL DEFAULT 'person', cause_task INTEGER NOT NULL DEFAULT 0, origin INTEGER NOT NULL DEFAULT 0, depth INTEGER NOT NULL DEFAULT 0, value INTEGER NOT NULL DEFAULT 3, effort INTEGER NOT NULL DEFAULT 3, due TEXT NOT NULL DEFAULT '',
 doer TEXT NOT NULL DEFAULT 'person', assignee INTEGER NOT NULL DEFAULT 0, job_id INTEGER NOT NULL DEFAULT 0, hold INTEGER NOT NULL DEFAULT 0, tries INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL DEFAULT 'open', until TEXT NOT NULL DEFAULT '', reason TEXT NOT NULL DEFAULT '',
 twin INTEGER NOT NULL DEFAULT 0, twin_score INTEGER NOT NULL DEFAULT 0, merged_into INTEGER NOT NULL DEFAULT 0, place INTEGER NOT NULL DEFAULT 0, place_why TEXT NOT NULL DEFAULT '', place_by INTEGER NOT NULL DEFAULT 0, placed_at INTEGER NOT NULL DEFAULT 0,
 done_n INTEGER NOT NULL DEFAULT 0, rev INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL, touched_at INTEGER NOT NULL, done_at INTEGER NOT NULL DEFAULT 0, UNIQUE(goal_id,n));
CREATE INDEX IF NOT EXISTS ix_tasks ON tasks(goal_id,status);
CREATE INDEX IF NOT EXISTS ix_tasks_who ON tasks(assignee,status);
CREATE INDEX IF NOT EXISTS ix_tasks_cause ON tasks(cause_task);
CREATE TABLE IF NOT EXISTS needs(task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE, need_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE, PRIMARY KEY(task_id,need_id));
CREATE INDEX IF NOT EXISTS ix_needs ON needs(need_id);
CREATE TABLE IF NOT EXISTS results(id INTEGER PRIMARY KEY AUTOINCREMENT, goal_id INTEGER NOT NULL REFERENCES goals(id) ON DELETE CASCADE, task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE, user_id INTEGER NOT NULL DEFAULT 0, job_id INTEGER NOT NULL DEFAULT 0, body TEXT NOT NULL, checks TEXT NOT NULL DEFAULT '[]', ideas TEXT NOT NULL DEFAULT '[]',
 status TEXT NOT NULL DEFAULT 'sent', note TEXT NOT NULL DEFAULT '', checked_by INTEGER NOT NULL DEFAULT 0, unread INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, checked_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_results ON results(task_id);
CREATE TABLE IF NOT EXISTS facts(id INTEGER PRIMARY KEY AUTOINCREMENT, goal_id INTEGER NOT NULL REFERENCES goals(id) ON DELETE CASCADE, task_id INTEGER NOT NULL DEFAULT 0, result_id INTEGER NOT NULL DEFAULT 0, user_id INTEGER NOT NULL DEFAULT 0, text TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'current', doubt INTEGER NOT NULL DEFAULT 0, old_id INTEGER NOT NULL DEFAULT 0, why TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_facts ON facts(goal_id,status);
CREATE TABLE IF NOT EXISTS fact_uses(fact_id INTEGER NOT NULL REFERENCES facts(id) ON DELETE CASCADE, task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE, result_id INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(fact_id,task_id,result_id));
CREATE INDEX IF NOT EXISTS ix_fact_uses ON fact_uses(task_id);
CREATE TABLE IF NOT EXISTS doubts(id INTEGER PRIMARY KEY AUTOINCREMENT, goal_id INTEGER NOT NULL REFERENCES goals(id) ON DELETE CASCADE, task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE, fact_id INTEGER NOT NULL REFERENCES facts(id) ON DELETE CASCADE, status TEXT NOT NULL DEFAULT 'open', note TEXT NOT NULL DEFAULT '', user_id INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, UNIQUE(task_id,fact_id));
CREATE TABLE IF NOT EXISTS events(id INTEGER PRIMARY KEY AUTOINCREMENT, goal_id INTEGER NOT NULL REFERENCES goals(id) ON DELETE CASCADE, task_id INTEGER NOT NULL DEFAULT 0, user_id INTEGER NOT NULL DEFAULT 0, what TEXT NOT NULL, was TEXT NOT NULL DEFAULT '', now TEXT NOT NULL DEFAULT '', text TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_events ON events(goal_id,id);
CREATE INDEX IF NOT EXISTS ix_events_task ON events(task_id,id);
CREATE TABLE IF NOT EXISTS jobs(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, goal_id INTEGER NOT NULL REFERENCES goals(id) ON DELETE CASCADE, task_id INTEGER NOT NULL DEFAULT 0, user_id INTEGER NOT NULL DEFAULT 0, kind TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'waiting', paid INTEGER NOT NULL DEFAULT 0, facts TEXT NOT NULL DEFAULT '[]', say TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, started_at INTEGER NOT NULL DEFAULT 0, ended_at INTEGER NOT NULL DEFAULT 0);
CREATE UNIQUE INDEX IF NOT EXISTS ux_jobs_live ON jobs(goal_id,kind,task_id) WHERE status IN ('waiting','running');
CREATE INDEX IF NOT EXISTS ix_jobs ON jobs(status);
CREATE INDEX IF NOT EXISTS ix_jobs_goal ON jobs(goal_id,id);
CREATE TABLE IF NOT EXISTS pages(id INTEGER PRIMARY KEY AUTOINCREMENT, task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, address TEXT NOT NULL, text TEXT NOT NULL, created_at INTEGER NOT NULL, UNIQUE(task_id,address));
CREATE TABLE IF NOT EXISTS remarks(id INTEGER PRIMARY KEY AUTOINCREMENT, task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, body TEXT NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_remarks ON remarks(task_id);
CREATE TABLE IF NOT EXISTS handovers(id INTEGER PRIMARY KEY AUTOINCREMENT, task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE, from_id INTEGER NOT NULL, to_id INTEGER NOT NULL, note TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'asked', answer TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, answered_at INTEGER NOT NULL DEFAULT 0);
CREATE UNIQUE INDEX IF NOT EXISTS ux_handovers ON handovers(task_id) WHERE status='asked';
CREATE INDEX IF NOT EXISTS ix_handovers ON handovers(to_id,status);
CREATE TABLE IF NOT EXISTS measures(id INTEGER PRIMARY KEY AUTOINCREMENT, goal_id INTEGER NOT NULL REFERENCES goals(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, value REAL NOT NULL, note TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_measures ON measures(goal_id,id);
CREATE TABLE IF NOT EXISTS tidy_kept(goal_id INTEGER NOT NULL REFERENCES goals(id) ON DELETE CASCADE, k TEXT NOT NULL, user_id INTEGER NOT NULL, until INTEGER NOT NULL, PRIMARY KEY(goal_id,k));
CREATE TABLE IF NOT EXISTS week_notes(workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, week TEXT NOT NULL, body TEXT NOT NULL, updated_at INTEGER NOT NULL, PRIMARY KEY(workspace_id,user_id,week));
`

type service struct {
	a    *platform.App
	bg   context.Context
	wake chan struct{}
	now  func() int64
	// every is the pause between two looks at the list of requests.
	every time.Duration
	// near lets the tests read pages from this machine. The program never sets it.
	near bool
}

func newService(bg context.Context, a *platform.App) *service {
	return &service{a: a, bg: bg, wake: make(chan struct{}, 1), now: platform.Now, every: 2 * time.Second}
}

func (s *service) nudge() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// reader is a database or a transaction.
type reader interface {
	All(q string, args ...any) ([]Row, error)
	One(q string, args ...any) (Row, error)
	Int(q string, args ...any) int64
}

// store offers the helpers of the database inside a transaction.
type store struct{ tx *sql.Tx }

func (s store) All(q string, args ...any) ([]Row, error) {
	rows, err := s.tx.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []Row{}
	for rows.Next() {
		vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		r := Row{}
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				r[c] = string(b)
			} else {
				r[c] = vals[i]
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s store) One(q string, args ...any) (Row, error) {
	rs, err := s.All(q, args...)
	if err != nil || len(rs) == 0 {
		return nil, err
	}
	return rs[0], nil
}

func (s store) Int(q string, args ...any) int64 {
	var n sql.NullInt64
	if s.tx.QueryRow(q, args...).Scan(&n) != nil {
		return 0
	}
	return n.Int64
}

func (s store) Run(q string, args ...any) error { _, err := s.tx.Exec(q, args...); return err }

func (s store) Changed(q string, args ...any) (int64, error) {
	r, err := s.tx.Exec(q, args...)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

func (s store) Insert(table string, r Row) (int64, error) {
	cols, marks, args := []string{}, []string{}, []any{}
	for k, v := range r {
		cols, marks, args = append(cols, k), append(marks, "?"), append(args, v)
	}
	res, err := s.tx.Exec("INSERT INTO "+table+"("+strings.Join(cols, ",")+") VALUES("+strings.Join(marks, ",")+")", args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// seen is the condition under which a person may see a goal g. It takes the person twice and whether the person owns
// the workspace. A closed goal whose lead has left can be opened by the owner of the workspace, so that it is not lost.
const seen = "(g.private=0 OR g.user_id=? OR EXISTS(SELECT 1 FROM goal_people p WHERE p.goal_id=g.id AND p.user_id=?) OR (?=1 AND NOT EXISTS(SELECT 1 FROM members m WHERE m.workspace_id=g.workspace_id AND m.user_id=g.user_id)))"

func seenArgs(c *ctx) []any {
	own := 0
	if c.Can("owner") {
		own = 1
	}
	return []any{c.UID(), c.UID(), own}
}

// goalOf loads a goal that this person may see.
func goalOf(db reader, c *ctx, id int64) (Row, error) {
	g, err := db.One("SELECT g.* FROM goals g WHERE g.id=? AND g.workspace_id=? AND "+seen, append([]any{id, c.WSID()}, seenArgs(c)...)...)
	if err != nil {
		return nil, err
	}
	if g == nil {
		return nil, platform.ErrNotFound
	}
	return g, nil
}

// goalOfTask returns the number of the goal of a task, or 0.
func (s *service) goalOfTask(id int64) int64 {
	return s.a.DB.Int("SELECT goal_id FROM tasks WHERE id=?", id)
}

// leads reports whether this person may change limits, start, pause and end the goal.
func leads(c *ctx, g Row) bool {
	return c.Can("manager") || c.Can("editor") && g.I("user_id") == c.UID()
}

// allowed reports whether a member may see and work on a goal.
func allowed(db reader, g Row, uid int64) bool {
	if db.Int("SELECT COUNT(*) FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? AND m.user_id=? AND m.role<>'viewer' AND u.status='active'", g.I("workspace_id"), uid) == 0 {
		return false
	}
	return !g.B("private") || g.I("user_id") == uid || db.Int("SELECT COUNT(*) FROM goal_people WHERE goal_id=? AND user_id=?", g.I("id"), uid) > 0
}

// act is one change of a goal: everything in it happens or nothing.
type act struct {
	store
	s     *service
	g     Row
	uid   int64
	after []func()
}

// later runs fn once the change is stored.
func (a *act) later(fn func()) { a.after = append(a.after, fn) }

// log writes one line of the history. was and now are task states when the state changes.
func (a *act) log(task int64, what, was, now, text string) error {
	_, err := a.Insert("events", Row{"goal_id": a.g.I("id"), "task_id": task, "user_id": a.uid, "what": what, "was": was, "now": now, "text": clean(text, 1000), "created_at": a.s.now()})
	return err
}

// task loads a task of this goal.
func (a *act) task(id int64) (Row, error) {
	t, err := a.One("SELECT * FROM tasks WHERE id=? AND goal_id=?", id, a.g.I("id"))
	if err == nil && t == nil {
		err = platform.ErrNotFound
	}
	return t, err
}

// move changes the state of a task and writes it down.
func (a *act) move(t Row, now, what, text string, set Row) error {
	if set == nil {
		set = Row{}
	}
	set["status"], set["touched_at"] = now, a.s.now()
	if err := a.set(t.I("id"), set); err != nil {
		return err
	}
	if !isOpen(now) || now == open {
		// nobody can be asked to take over a task that is finished, gone or back on the list
		if err := a.Run("UPDATE handovers SET status='ended',answered_at=? WHERE task_id=? AND status='asked'", a.s.now(), t.I("id")); err != nil {
			return err
		}
	}
	return a.log(t.I("id"), what, t.S("status"), now, text)
}

func (a *act) set(id int64, r Row) error {
	sets, args := []string{"rev=rev+1"}, []any{}
	for k, v := range r {
		sets, args = append(sets, k+"=?"), append(args, v)
	}
	return a.Run("UPDATE tasks SET "+strings.Join(sets, ",")+" WHERE id=?", append(args, id)...)
}

func (a *act) today() string { return dayOf(a.s.now(), zone(a.g.S("tz"))) }

func (a *act) openCount() int64 {
	return a.Int("SELECT COUNT(*) FROM tasks WHERE goal_id=? AND status IN ('open','working','checking')", a.g.I("id"))
}

func (a *act) active() bool { return a.g.S("status") == "active" }

const (
	notActive = platform.UserError("This goal is not running. Its lead can let it go on.")
	isClosed  = platform.UserError("This goal has ended. Its list can be read, not changed.")
)

func closed(g Row) bool { return g.S("status") == "finished" || g.S("status") == "stopped" }

// change is the only way to alter a goal and its list. load finds the goal inside the transaction.
func (s *service) change(uid int64, load func(store) (Row, error), fn func(*act) error) error {
	t, err := s.a.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = t.Rollback() }()
	x := &act{store: store{t}, s: s, uid: uid}
	if x.g, err = load(x.store); err != nil {
		return err
	}
	if err := fn(x); err != nil {
		return err
	}
	if err := x.settle(); err != nil {
		return err
	}
	if err := t.Commit(); err != nil {
		return err
	}
	for _, f := range x.after {
		f()
	}
	s.tell(x.g.I("id"))
	s.nudge()
	return nil
}

// do changes a goal on behalf of a person.
func (s *service) do(c *ctx, goal int64, fn func(*act) error) error {
	return s.change(c.UID(), func(db store) (Row, error) { return goalOf(db, c, goal) }, fn)
}

// own changes a goal on behalf of the program itself.
func (s *service) own(goal int64, fn func(*act) error) error {
	return s.change(0, func(db store) (Row, error) {
		g, err := db.One("SELECT * FROM goals WHERE id=?", goal)
		if err == nil && g == nil {
			err = platform.ErrNotFound
		}
		return g, err
	}, fn)
}

// tell lets open pages know that a goal changed. It carries a number and no text.
func (s *service) tell(id int64) {
	g, _ := s.a.DB.One("SELECT * FROM goals WHERE id=?", id)
	if g == nil {
		return
	}
	if !g.B("private") {
		s.a.Hub.Publish(fmt.Sprintf("ws:%d", g.I("workspace_id")), "goal", Row{"id": id})
		return
	}
	ps, _ := s.a.DB.All("SELECT user_id FROM goal_people WHERE goal_id=? UNION SELECT ?", id, g.I("user_id"))
	for _, p := range ps {
		s.a.Hub.Publish(fmt.Sprintf("user:%d", p.I("user_id")), "goal", Row{"id": id})
	}
}

// notify tells a person something once the change is stored, unless it was their own doing.
func (a *act) notify(uid int64, title, href string) {
	if uid > 0 && uid != a.uid {
		a.later(func() { a.s.a.Notify(uid, title, href) })
	}
}

// halt pauses the goal by a rule and tells its lead.
func (a *act) halt(why string) error {
	if err := a.Run("UPDATE goals SET status='paused',halt=? WHERE id=?", why, a.g.I("id")); err != nil {
		return err
	}
	a.g["status"], a.g["halt"] = "paused", why
	if err := a.quiet(); err != nil {
		return err
	}
	a.notify(a.g.I("user_id"), "“"+short(a.g.S("title"))+"” was paused: "+why, fmt.Sprintf("/app/goals/%d", a.g.I("id")))
	return a.log(0, "paused by a rule", "", "", why)
}

// quiet withdraws requests that have not been sent. One that is out is not repeated: its answer is kept when it comes.
func (a *act) quiet() error {
	if err := a.Run("UPDATE tasks SET status='open',job_id=0,touched_at=?1,rev=rev+1 WHERE goal_id=?2 AND job_id IN (SELECT id FROM jobs WHERE goal_id=?2 AND status='waiting')", a.s.now(), a.g.I("id")); err != nil {
		return err
	}
	return a.Run("UPDATE jobs SET status='withdrawn',say='The goal was paused before this request was sent.',ended_at=? WHERE goal_id=? AND status='waiting'", a.s.now(), a.g.I("id"))
}

// settle wakes postponed tasks and applies the stop rules. It runs at the end of every change and every minute.
func (a *act) settle() error {
	if !a.active() {
		return nil
	}
	ts, err := a.All("SELECT * FROM tasks WHERE goal_id=? AND status='postponed' AND until<=? ORDER BY n", a.g.I("id"), a.today())
	if err != nil {
		return err
	}
	for _, t := range ts {
		now, text := open, "The day it was postponed to has come."
		if a.openCount() >= a.g.I("max_open") {
			now, text = proposed, "The day it was postponed to has come, but the list is full. It waits for a yes."
		}
		uid := a.uid
		a.uid = 0
		err := a.move(t, now, "came back", text, Row{"until": "", "reason": ""})
		a.uid = uid
		if err != nil {
			return err
		}
	}
	if e := a.g.S("ends_on"); e != "" && a.today() > e {
		return a.halt("The end date, " + sayDay(e) + ", has passed.")
	}
	if a.g.B("stop_measure") && a.g.S("measure") != "" && reached(a.g) {
		return a.halt("The target is reached: " + a.g.S("measure") + " is at " + a.g.S("m_now") + ".")
	}
	if n := a.g.I("stop_dry"); n > 0 {
		last, err := a.All("SELECT t.id,(SELECT COUNT(*) FROM tasks k WHERE k.cause_task=t.id AND k.status NOT IN ('declined','merged'))+(SELECT COUNT(*) FROM jobs j WHERE j.task_id=t.id AND j.status IN ('waiting','running')) AS k FROM tasks t WHERE t.goal_id=? AND t.status='done' AND t.done_n>? ORDER BY t.done_n DESC LIMIT ?", a.g.I("id"), a.g.I("dry_from"), n)
		if err != nil {
			return err
		}
		dry := int64(len(last)) == n
		for _, t := range last {
			dry = dry && t.I("k") == 0
		}
		if dry {
			return a.halt(plural(n, "finished task") + " in a row added nothing new.")
		}
	}
	return nil
}

func reached(g Row) bool {
	from, to, now := real(g["m_from"]), real(g["m_to"]), real(g["m_now"])
	if from == to {
		return false
	}
	return to > from && now >= to || to < from && now <= to
}

func real(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int64:
		return float64(x)
	}
	return 0
}

// model is the connection a workspace uses, its own or the shared one.
func (s *service) model(ws int64) agent.Model {
	t := .3
	w, _ := s.a.DB.One("SELECT * FROM workspaces WHERE id=?", ws)
	if w.S("llm_base") != "" && w.S("llm_model") != "" {
		return agent.Model{Base: w.S("llm_base"), Name: w.S("llm_model"), Key: s.a.Open(w.S("llm_key")), AllowPrivate: s.a.Cfg.AllowPrivateNet, Temperature: &t, MaxTokens: 3000}
	}
	return agent.Model{Base: s.a.Cfg.LLMBase, Name: s.a.Cfg.LLMModel, Key: s.a.Cfg.LLMKey, AllowPrivate: true, Temperature: &t, MaxTokens: 3000}
}

// tick keeps goals honest while nobody looks: dates pass and people leave.
func (s *service) tick(context.Context) {
	gs, err := s.a.DB.All("SELECT id,tz,ends_on FROM goals WHERE status='active' AND (ends_on<>'' OR EXISTS(SELECT 1 FROM tasks t WHERE t.goal_id=goals.id AND t.status='postponed'))")
	if err != nil {
		return
	}
	for _, g := range gs {
		day := dayOf(s.now(), zone(g.S("tz")))
		if g.S("ends_on") != "" && day > g.S("ends_on") || s.a.DB.Int("SELECT COUNT(*) FROM tasks WHERE goal_id=? AND status='postponed' AND until<=?", g.I("id"), day) > 0 {
			_ = s.own(g.I("id"), func(*act) error { return nil })
		}
	}
	// tasks of people who left the workspace go back on the list
	ts, _ := s.a.DB.All("SELECT t.id,t.goal_id FROM tasks t JOIN goals g ON g.id=t.goal_id WHERE t.assignee>0 AND t.status IN ('working','checking') AND NOT EXISTS(SELECT 1 FROM members m WHERE m.workspace_id=g.workspace_id AND m.user_id=t.assignee) LIMIT 500")
	for _, x := range ts {
		_ = s.own(x.I("goal_id"), func(a *act) error {
			t, err := a.task(x.I("id"))
			if err != nil || t.I("assignee") == 0 || t.S("status") == checking {
				if err == nil && t.I("assignee") > 0 {
					return a.set(t.I("id"), Row{"assignee": 0})
				}
				return err
			}
			return a.move(t, open, "put back", "The person who had taken it is no longer in the workspace.", Row{"assignee": 0})
		})
	}
	_, _ = s.a.DB.Run("UPDATE handovers SET status='ended',answered_at=? WHERE status='asked' AND NOT EXISTS(SELECT 1 FROM tasks t JOIN goals g ON g.id=t.goal_id JOIN members m ON m.workspace_id=g.workspace_id AND m.user_id=handovers.to_id WHERE t.id=handovers.task_id)", s.now())
}

// Setup adds the product to the platform.
func Setup(bg context.Context, a *platform.App) error {
	s := newService(bg, a)
	if err := s.prepare(); err != nil {
		return err
	}
	s.start()
	return nil
}

func (s *service) prepare() error {
	if _, err := s.a.DB.Exec(schema); err != nil {
		return err
	}
	if err := s.modules(); err != nil {
		return err
	}
	s.goalRoutes()
	s.taskRoutes()
	s.askRoutes()
	s.resultRoutes()
	s.factRoutes()
	s.tidyRoutes()
	s.reviewRoutes()
	s.apiRoutes()
	s.a.Dashboard = s.desk
	return s.recover()
}
