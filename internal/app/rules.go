package app

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// The rules in this file need no database and no language model. They decide the order of the list, which tasks
// look alike, when a goal should stop and how long it may still take.

// Task states. Open tasks are the ones a goal has to get through.
const (
	proposed  = "proposed"
	open      = "open"
	working   = "working"
	checking  = "checking"
	done      = "done"
	dropped   = "dropped"
	declined  = "declined"
	postponed = "postponed"
	merged    = "merged"
)

func isOpen(s string) bool { return s == open || s == working || s == checking }

// Item is what the order needs to know about one task.
type Item struct {
	ID, N         int64
	Value, Effort int64 // 1 to 5
	Due, Status   string
	Needs         []int64
	Place         int64 // set by a person, 0 when calculated
	PlacedAt      int64
}

// Weights say how much each part of the sum counts in a goal.
type Weights struct{ Value, Effort, Waiting, Date int64 }

// Part is one summand of a score.
type Part struct {
	Name  string
	Times int64 // weight
	Of    int64 // 0 to 5
	Sum   int64
	Say   string
}

// Ranked is a task with its place and the sum behind it.
type Ranked struct {
	Item
	Score      int64
	Parts      []Part
	Rank       int64 // shown place
	Calculated int64 // place without the decision of a person
	Blocked    bool
	Waits      []int64 // open tasks it waits for
	Stuck      []int64 // tasks it needs that will not be done
}

func clamp(n, lo, hi int64) int64 { return max(lo, min(hi, n)) }

// urgency turns a date into 0 to 5 points.
func urgency(due, today string) (int64, string) {
	if due == "" {
		return 0, "no date"
	}
	n := daysBetween(today, due)
	switch {
	case n < 0:
		return 5, plural(-n, "day") + " late"
	case n == 0:
		return 5, "due today"
	case n == 1:
		return 5, "due tomorrow"
	case n <= 3:
		return 4, fmt.Sprintf("due in %d days", n)
	case n <= 7:
		return 3, fmt.Sprintf("due in %d days", n)
	case n <= 14:
		return 2, fmt.Sprintf("due in %d days", n)
	case n <= 30:
		return 1, fmt.Sprintf("due in %d days", n)
	}
	return 0, fmt.Sprintf("due in %d days", n)
}

func plural(n int64, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return fmt.Sprintf("%d %ss", n, w)
}

// Order ranks the open tasks. all holds every task of the goal, because a finished or dropped task decides whether
// another one can start.
func Order(all []Item, w Weights, today string) []Ranked {
	state, users := map[int64]string{}, map[int64][]int64{}
	for _, t := range all {
		state[t.ID] = t.Status
	}
	for _, t := range all {
		if isOpen(t.Status) || t.Status == postponed {
			for _, n := range t.Needs {
				users[n] = append(users[n], t.ID)
			}
		}
	}
	out := []Ranked{}
	for _, t := range all {
		if !isOpen(t.Status) {
			continue
		}
		r := Ranked{Item: t}
		for _, n := range t.Needs {
			switch s := state[n]; s {
			case done:
			case dropped, declined, "":
				r.Stuck = append(r.Stuck, n)
			default:
				r.Waits = append(r.Waits, n)
			}
		}
		r.Blocked = len(r.Waits)+len(r.Stuck) > 0
		// how many tasks wait for this one, directly or through others; five are enough for full points
		seen, q := map[int64]bool{t.ID: true}, []int64{t.ID}
		for len(q) > 0 && len(seen) <= 5 {
			for _, u := range users[q[0]] {
				if !seen[u] {
					seen[u] = true
					q = append(q, u)
				}
			}
			q = q[1:]
		}
		wait := min(5, int64(len(seen))-1)
		say := "nothing waits for it"
		if wait == 5 {
			say = "5 or more tasks wait for it"
		} else if wait == 1 {
			say = "1 task waits for it"
		} else if wait > 1 {
			say = fmt.Sprintf("%d tasks wait for it", wait)
		}
		u, when := urgency(t.Due, today)
		light := 6 - clamp(t.Effort, 1, 5)
		v := clamp(t.Value, 1, 5)
		r.Parts = []Part{
			{"value", w.Value, v, w.Value * v, fmt.Sprintf("value %d of 5", v)},
			{"ease", w.Effort, light, w.Effort * light, fmt.Sprintf("effort %d, so ease %d", 6-light, light)},
			{"waiting", w.Waiting, wait, w.Waiting * wait, say},
			{"date", w.Date, u, w.Date * u, when},
		}
		for _, p := range r.Parts {
			r.Score += p.Sum
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b Ranked) int {
		if a.Blocked != b.Blocked {
			if a.Blocked {
				return 1
			}
			return -1
		}
		if a.Score != b.Score {
			return int(b.Score - a.Score)
		}
		return int(a.N - b.N)
	})
	placed := []Ranked{}
	for i := range out {
		out[i].Calculated = int64(i + 1)
	}
	free := make([]Ranked, 0, len(out))
	for _, r := range out {
		if r.Place > 0 {
			placed = append(placed, r)
		} else {
			free = append(free, r)
		}
	}
	slices.SortStableFunc(placed, func(a, b Ranked) int {
		if a.Place != b.Place {
			return int(a.Place - b.Place)
		}
		return int(a.PlacedAt - b.PlacedAt)
	})
	res := make([]Ranked, 0, len(out))
	for len(free)+len(placed) > 0 {
		if len(placed) > 0 && (placed[0].Place <= int64(len(res)+1) || len(free) == 0) {
			res, placed = append(res, placed[0]), placed[1:]
		} else {
			res, free = append(res, free[0]), free[1:]
		}
	}
	for i := range res {
		res[i].Rank = int64(i + 1)
	}
	return res
}

// Circle returns the tasks of a circle that would appear if task needed need, or nil.
// The first waits for the second and so on.
func Circle(needs map[int64][]int64, task, need int64) []int64 {
	if task == need {
		return []int64{task}
	}
	from, q := map[int64]int64{need: 0}, []int64{need}
	for len(q) > 0 {
		x := q[0]
		q = q[1:]
		for _, y := range needs[x] {
			if _, seen := from[y]; seen {
				continue
			}
			from[y] = x
			if y == task {
				path := []int64{}
				for z := x; z != 0; z = from[z] {
					path = append(path, z)
				}
				path = append(path, task)
				slices.Reverse(path) // each waits for the one after it, the last for the first
				return path
			}
			q = append(q, y)
		}
	}
	return nil
}

// ---- text ----

// clean removes control characters, invisible characters and characters that turn the direction of the text around
// them, and limits the length. Right-to-left letters stay as they are.
func clean(s string, n int) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\r\n", "\n")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r == '\r':
			return '\n'
		case unicode.IsControl(r), r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == 0x200E, r == 0x200F, r == 0x061C, r == 0xFEFF, r == 0x200B, r == 0x2060:
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return strings.TrimSpace(s)
}

// line is clean for a text that has to stay on one line.
func line(s string, n int) string { return strings.Join(strings.Fields(clean(s, n)), " ") }

// lines splits a text into its lines without bullets and empty lines.
func lines(s string) []string {
	out := []string{}
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		l = strings.TrimSpace(l)
		for _, b := range []string{"- ", "* ", "• "} {
			l = strings.TrimSpace(strings.TrimPrefix(l, b))
		}
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

var small = map[string]bool{"a": true, "an": true, "the": true, "of": true, "for": true, "to": true, "and": true, "in": true, "on": true, "at": true, "with": true, "our": true, "we": true, "is": true, "are": true, "that": true, "this": true, "it": true, "be": true, "by": true, "from": true, "or": true, "all": true, "some": true, "please": true}

// words are the words that carry the meaning of a title, in lower case and without endings.
func words(s string) []string {
	out := []string{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) }) {
		if small[w] {
			continue
		}
		if len(w) > 4 && w[0] < 128 {
			for _, e := range []string{"ies", "ing", "es", "ed", "s"} {
				if strings.HasSuffix(w, e) && len(w)-len(e) >= 3 && !strings.HasSuffix(w, "ss") {
					w = strings.TrimSuffix(w, e)
					if e == "ies" {
						w += "y"
					}
					break
				}
			}
			if len(w) > 4 {
				w = strings.TrimSuffix(w, "e")
			}
		}
		out = append(out, w)
	}
	return out
}

// Print is the comparable form of a title.
type Print struct {
	plain   string
	set     map[string]bool
	numbers string
	pairs   map[string]int
	total   int
}

// print3 prepares a title for comparing.
func print3(s string) Print {
	p := Print{set: map[string]bool{}, pairs: map[string]int{}}
	ws, nums := words(s), []string{}
	for _, w := range ws {
		p.set[w] = true
		if strings.IndexFunc(w, unicode.IsDigit) >= 0 {
			nums = append(nums, w)
		}
	}
	slices.Sort(nums)
	p.plain, p.numbers = strings.Join(ws, " "), strings.Join(nums, " ")
	r := []rune(p.plain)
	for i := 0; i+1 < len(r); i++ {
		p.pairs[string(r[i:i+2])]++
		p.total++
	}
	return p
}

const alike = 62 // percent from which two titles count as near-duplicates

// likeness compares two titles from 0 to 100. Titles with different numbers are different tasks: "Call shop 1" is
// not "Call shop 2".
func likeness(a, b Print) int64 {
	if a.plain == "" || b.plain == "" {
		return 0
	}
	if a.plain == b.plain {
		return 100
	}
	if a.numbers != b.numbers {
		return 0
	}
	both := 0
	for w := range a.set {
		if b.set[w] {
			both++
		}
	}
	share := 100 * both / (len(a.set) + len(b.set) - both)
	common := 0
	for k, n := range a.pairs {
		common += min(n, b.pairs[k])
	}
	dice := 0
	if a.total+b.total > 0 {
		dice = 200 * common / (a.total + b.total)
	}
	if len(a.set) == 1 && len(b.set) == 1 && a.total > 5 && b.total > 5 {
		return int64(min(99, dice)) // scripts without spaces have one long word
	}
	// long words that differ by a letter count through the letter pairs, a different order of words through the set
	return int64(min(99, max(share, (share+2*dice)/3)))
}

// Twin is a task that looks like another.
type Twin struct {
	ID    int64
	Score int64
}

// Likest finds the most similar of the prepared titles.
func Likest(title Print, others map[int64]Print) Twin {
	best := Twin{}
	for id, o := range others {
		if s := likeness(title, o); s > best.Score || s == best.Score && s > 0 && id < best.ID {
			best = Twin{id, s}
		}
	}
	return best
}

// Couple is a pair of open tasks that may be one.
type Couple struct {
	A, B  int64 // A is the older one
	Score int64
}

// Couples finds near-duplicates in a long list. Words that occur in very many titles do not lead to a comparison, so
// that thousands of tasks stay quick.
func Couples(ids []int64, prints map[int64]Print) []Couple {
	index := map[string][]int64{}
	for _, id := range ids {
		for w := range prints[id].set {
			index[w] = append(index[w], id)
		}
	}
	seen, out := map[[2]int64]bool{}, []Couple{}
	for _, l := range index {
		if len(l) > 60 {
			continue
		}
		for i, a := range l {
			for _, b := range l[i+1:] {
				k := [2]int64{min(a, b), max(a, b)}
				if seen[k] {
					continue
				}
				seen[k] = true
				if s := likeness(prints[a], prints[b]); s >= alike {
					out = append(out, Couple{k[0], k[1], s})
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b Couple) int {
		if a.Score != b.Score {
			return int(b.Score - a.Score)
		}
		if a.A != b.A {
			return int(a.A - b.A)
		}
		return int(a.B - b.B)
	})
	return out
}

// ---- days ----

const dayForm = "2006-01-02"

func zone(name string) *time.Location {
	if l, err := time.LoadLocation(name); err == nil && name != "" && name != "Local" {
		return l
	}
	return time.UTC
}

// dayOf is the calendar day of a moment in a time zone.
func dayOf(at int64, z *time.Location) string { return time.Unix(at, 0).In(z).Format(dayForm) }

// dayStart is the first second of a day, also when the clocks are changed at midnight.
func dayStart(day string, z *time.Location) int64 {
	d, err := time.Parse(dayForm, day)
	if err != nil {
		return 0
	}
	t := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, z)
	for dayOf(t.Unix(), z) < day {
		t = t.Add(30 * time.Minute)
	}
	return t.Unix()
}

func validDay(s string) bool {
	t, err := time.Parse(dayForm, s)
	return err == nil && t.Year() >= 2000 && t.Year() <= 2200
}

// addDays counts calendar days, never hours, so a clock change does not matter.
func addDays(day string, n int64) string {
	d, err := time.Parse(dayForm, day)
	if err != nil {
		return day
	}
	return d.AddDate(0, 0, int(n)).Format(dayForm)
}

func daysBetween(a, b string) int64 {
	x, e1 := time.Parse(dayForm, a)
	y, e2 := time.Parse(dayForm, b)
	if e1 != nil || e2 != nil {
		return 0
	}
	return int64(y.Sub(x) / (24 * time.Hour))
}

// monday is the first day of the week that a day belongs to.
func monday(day string) string {
	d, err := time.Parse(dayForm, day)
	if err != nil {
		return day
	}
	return addDays(day, -int64((int(d.Weekday())+6)%7))
}

func sayDay(day string) string {
	d, err := time.Parse(dayForm, day)
	if err != nil {
		return day
	}
	return d.Format("2 Jan 2006")
}

// ---- forecast ----

// Pace is what happened on one day.
type Pace struct{ Closed, Added int64 }

// Forecast is an honest guess: a range, or the reason why there is none.
type Forecast struct {
	From, To string // days, empty when no range can be given
	Say      string
	Never    int64 // percent of the trials that did not end within a year
	Known    bool
}

const (
	leastClosed = 5
	leastDays   = 5
	trials      = 500
)

// Foretell repeats the past days in random order until the list is empty, 500 times, and reads the range from the
// trials. The same list gives the same answer.
func Foretell(open int64, past []Pace, today string, off func(string) bool, seed uint64) Forecast {
	if open == 0 {
		return Forecast{Say: "The list is empty. Decide whether the goal is reached."}
	}
	closed, added := int64(0), int64(0)
	for _, p := range past {
		closed += p.Closed
		added += p.Added
	}
	if closed < leastClosed || len(past) < leastDays {
		return Forecast{Say: fmt.Sprintf("Too early to say. A forecast needs %d finished tasks and %d days of work. So far: %s, %s.", leastClosed, leastDays, plural(closed, "finished task"), plural(int64(len(past)), "day"))}
	}
	rnd := rand.New(rand.NewPCG(seed, 11))
	ends, never := []int64{}, int64(0)
	calendar := make([]bool, 366)
	for i := range calendar {
		calendar[i] = off != nil && off(addDays(today, int64(i)))
	}
	for range trials {
		left, day := open, int64(0)
		for left > 0 && day < 365 {
			day++
			if calendar[day] {
				continue
			}
			p := past[rnd.IntN(len(past))]
			left += p.Added - p.Closed
		}
		if left > 0 {
			never++
		} else {
			ends = append(ends, day)
		}
	}
	f := Forecast{Never: never * 100 / trials, Known: true}
	pace := fmt.Sprintf("%s closed and %d added on %s", plural(closed, "task"), added, plural(int64(len(past)), "day"))
	if f.Never >= 50 {
		f.Known = false
		f.Say = "No end in sight: the list grows as fast as it shrinks (" + pace + ")."
		return f
	}
	slices.Sort(ends)
	f.From, f.To = addDays(today, ends[len(ends)*15/100]), addDays(today, ends[min(len(ends)-1, len(ends)*85/100)])
	f.Say = "From " + pace + ". In 7 of 10 trials the end falls in this range."
	if f.Never > 0 {
		f.Say += fmt.Sprintf(" In %d%% of the trials the list did not end within a year.", max(1, f.Never))
	}
	return f
}

// ---- recipes ----

// Step is one task of a recipe. Needs holds the numbers of earlier or later steps.
type Step struct {
	Title, Why, Proof, Material string
	Value, Effort               int64
	Needs                       []int
}

// ReadSteps understands the written form of a recipe:
//
//  1. Count the stock
//     why: The order depends on it
//     done when: Every shelf has a number
//     value: 4
//     effort: 2
//     after: 1, 3
func ReadSteps(text string) ([]Step, error) {
	out := []Step{}
	fail := func(f string, a ...any) ([]Step, error) { return nil, userErr(fmt.Sprintf(f, a...)) }
	for _, l := range strings.Split(clean(text, 100000), "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		num, rest, ok := strings.Cut(l, ".")
		if n, err := strconv.Atoi(strings.TrimSpace(num)); ok && err == nil {
			if n != len(out)+1 {
				return fail("Step %d comes after step %d. Number the steps 1, 2, 3.", n, len(out))
			}
			out = append(out, Step{Title: line(rest, 200), Value: 3, Effort: 3})
			continue
		}
		if len(out) == 0 {
			return fail("Start with “1. ” and the title of the first step.")
		}
		s := &out[len(out)-1]
		key, val, ok := strings.Cut(l, ":")
		val = strings.TrimSpace(val)
		if !ok {
			return fail("Step %d has a line without a name: “%s”. Use why, done when, needs, value, effort or after.", len(out), short(l))
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "why":
			s.Why = line(val, 1000)
		case "done when":
			if s.Proof != "" {
				s.Proof += "\n"
			}
			s.Proof += line(val, 500)
		case "needs":
			s.Material = line(val, 1000)
		case "value", "effort":
			n, err := strconv.ParseInt(val, 10, 64)
			if err != nil || n < 1 || n > 5 {
				return fail("Value and effort are numbers from 1 to 5 (step %d).", len(out))
			}
			if strings.EqualFold(strings.TrimSpace(key), "value") {
				s.Value = n
			} else {
				s.Effort = n
			}
		case "after":
			for _, p := range strings.Split(val, ",") {
				n, err := strconv.Atoi(strings.TrimSpace(p))
				if err != nil {
					return fail("“after” takes step numbers with commas between them (step %d).", len(out))
				}
				if !slices.Contains(s.Needs, n) {
					s.Needs = append(s.Needs, n)
				}
			}
		default:
			return fail("“%s” is not a line of a step. Use why, done when, needs, value, effort or after.", short(key))
		}
	}
	if len(out) == 0 || len(out) > 100 {
		return fail("A recipe has 1 to 100 steps.")
	}
	needs := map[int64][]int64{}
	for i, s := range out {
		n := i + 1
		switch {
		case s.Title == "":
			return fail("Step %d has no title.", n)
		case s.Why == "":
			return fail("Step %d does not say why it exists.", n)
		case s.Proof == "":
			return fail("Step %d does not say when it is done.", n)
		}
		for _, d := range s.Needs {
			if d < 1 || d > len(out) {
				return fail("Step %d comes after step %d, which does not exist.", n, d)
			}
			if Circle(needs, int64(n), int64(d)) != nil {
				return fail("Steps %d and %d wait for each other.", n, d)
			}
			needs[int64(n)] = append(needs[int64(n)], int64(d))
		}
	}
	return out, nil
}

// WriteSteps is the opposite of ReadSteps.
func WriteSteps(ss []Step) string {
	var b strings.Builder
	for i, s := range ss {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%d. %s\n   why: %s\n", i+1, line(s.Title, 200), line(s.Why, 1000))
		for _, p := range lines(s.Proof) {
			fmt.Fprintf(&b, "   done when: %s\n", line(p, 500))
		}
		if s.Material != "" {
			fmt.Fprintf(&b, "   needs: %s\n", line(s.Material, 1000))
		}
		fmt.Fprintf(&b, "   value: %d\n   effort: %d\n", s.Value, s.Effort)
		if len(s.Needs) > 0 {
			ns := []string{}
			for _, n := range s.Needs {
				ns = append(ns, strconv.Itoa(n))
			}
			b.WriteString("   after: " + strings.Join(ns, ", ") + "\n")
		}
	}
	return b.String()
}

func short(s string) string {
	if r := []rune(s); len(r) > 60 {
		return strings.TrimSpace(string(r[:60])) + "…"
	}
	return s
}
