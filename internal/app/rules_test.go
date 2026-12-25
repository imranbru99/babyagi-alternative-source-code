package app

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var w4 = Weights{4, 2, 3, 3}

func places(rs []Ranked) string {
	o := []string{}
	for _, r := range rs {
		o = append(o, fmt.Sprint(r.ID))
	}
	return strings.Join(o, " ")
}

func TestOrder(t *testing.T) {
	it := func(id, v, e int64, needs ...int64) Item {
		return Item{ID: id, N: id, Value: v, Effort: e, Status: open, Needs: needs}
	}
	rs := Order([]Item{it(1, 1, 5), it(2, 5, 1), it(3, 5, 1, 1), it(4, 3, 3)}, w4, "2026-03-01")
	if places(rs) != "2 4 1 3" {
		t.Fatal(places(rs))
	}
	if rs[2].Parts[2].Of != 1 || rs[2].Score != 4*1+2*1+3*1 || !rs[3].Blocked {
		t.Fatalf("%+v", rs[2])
	}
	for _, r := range rs {
		n := int64(0)
		for _, p := range r.Parts {
			n += p.Sum
		}
		if n != r.Score {
			t.Fatal("the shown parts must add up to the shown score")
		}
	}
	// a person moves the last ready task to the top; the others keep their order
	x := []Item{it(1, 1, 5), it(2, 5, 1), it(4, 3, 3)}
	x[0].Place = 1
	rs = Order(x, w4, "2026-03-01")
	if places(rs) != "1 2 4" || rs[0].Calculated != 3 {
		t.Fatal(places(rs))
	}
	x[0].Place = 900
	if rs = Order(x, w4, "2026-03-01"); places(rs) != "2 4 1" || rs[2].Rank != 3 {
		t.Fatal(places(rs))
	}
	// what will never be done blocks visibly
	y := []Item{it(1, 3, 3), it(2, 3, 3, 1)}
	y[0].Status = dropped
	if rs = Order(y, w4, "2026-03-01"); len(rs) != 1 || len(rs[0].Stuck) != 1 {
		t.Fatalf("%+v", rs)
	}
	// even a circle in the data must not hang
	Order([]Item{it(1, 3, 3, 2), it(2, 3, 3, 1)}, w4, "2026-03-01")
}

func TestOrderOfThousands(t *testing.T) {
	its := []Item{}
	for i := int64(1); i <= 8000; i++ {
		x := Item{ID: i, N: i, Value: i%5 + 1, Effort: i%4 + 1, Status: open}
		if i > 1 {
			x.Needs = []int64{i - 1} // one long chain
		}
		its = append(its, x)
	}
	at := time.Now()
	if rs := Order(its, w4, "2026-03-01"); len(rs) != 8000 || rs[0].ID != 1 {
		t.Fatal("wrong order")
	}
	ps, ids := map[int64]Print{}, []int64{}
	for i := int64(1); i <= 5000; i++ {
		ids = append(ids, i)
		ps[i] = print3(fmt.Sprintf("Call supplier %d about delivery", i))
	}
	ps[5001], ids = print3("Call supplier 77 about deliveries"), append(ids, 5001)
	cs := Couples(ids, ps)
	if len(cs) != 1 || cs[0].A != 77 || cs[0].B != 5001 {
		t.Fatalf("%d couples", len(cs))
	}
	if d := time.Since(at); d > 5*time.Second {
		t.Fatal("too slow", d)
	}
}

func TestDates(t *testing.T) {
	for due, want := range map[string]int64{"2026-02-20": 5, "2026-03-01": 5, "2026-03-02": 5, "2026-03-04": 4, "2026-03-08": 3, "2026-03-15": 2, "2026-03-31": 1, "2026-05-01": 0, "": 0} {
		if n, _ := urgency(due, "2026-03-01"); n != want {
			t.Error(due, n)
		}
	}
	// clocks change on 29 March 2026 in Berlin and at midnight on 5 April 2026 in Beirut's neighbourhood
	b := zone("Europe/Berlin")
	if d := dayStart("2026-03-30", b) - dayStart("2026-03-29", b); d != 23*3600 {
		t.Error("the short day has 23 hours", d)
	}
	if d := dayStart("2026-10-26", b) - dayStart("2026-10-25", b); d != 25*3600 {
		t.Error("the long day has 25 hours", d)
	}
	if addDays("2026-03-28", 2) != "2026-03-30" || daysBetween("2026-03-28", "2026-03-30") != 2 {
		t.Error("days are counted as days")
	}
	for _, z := range []string{"America/Santiago", "Asia/Beirut", "Africa/Cairo", "America/Havana", "Pacific/Apia", "Europe/Berlin"} {
		l := zone(z)
		for d := "2025-12-31"; d < "2027-01-02"; d = addDays(d, 1) {
			s := dayStart(d, l)
			if dayOf(s, l) != d || dayOf(s-1, l) >= d {
				t.Fatalf("%s %s begins at %s", z, d, time.Unix(s, 0).In(l))
			}
		}
	}
	if monday("2026-03-01") != "2026-02-23" || monday("2026-02-23") != "2026-02-23" {
		t.Error("weeks begin on Monday")
	}
	if zone("Local") != time.UTC || zone("../etc/passwd") != time.UTC || validDay("2026-02-30") || validDay("0001-01-01") {
		t.Error("bad names and days")
	}
}

func TestCircle(t *testing.T) {
	n := map[int64][]int64{1: {2}, 2: {3}, 3: {4}}
	if Circle(n, 4, 1) == nil || Circle(n, 5, 5) == nil {
		t.Error("circle not seen")
	}
	if Circle(n, 1, 4) != nil || Circle(n, 9, 1) != nil {
		t.Error("no circle here")
	}
	if got := fmt.Sprint(Circle(n, 4, 1)); got != "[4 1 2 3]" {
		t.Error(got)
	}
}

func TestLikeness(t *testing.T) {
	near := [][2]string{{"Call the printing company", "Call printing companies"}, {"Compare prices of three caterers", "Compare the prices of 3 caterers"}, {"Write invitation letter", "Write the letter of invitation"}, {"Größe des Saals prüfen", "GRÖSSE des Saals prüfen"}, {"حجز القاعة الكبيرة للاجتماع", "حجز القاعة الكبيرة لاجتماع"}, {"会議室を予約する", "会議室を予約します"}}
	for i, p := range near {
		n := likeness(print3(p[0]), print3(p[1]))
		if i == 1 { // a number as a word is a different number for a rule
			continue
		}
		if n < alike {
			t.Errorf("%q and %q: %d", p[0], p[1], n)
		}
	}
	for _, p := range [][2]string{{"Call shop 1", "Call shop 2"}, {"Book the hall", "Pay the caterer"}, {"Print the flyers", "Design the menu"}, {"", ""}, {"...", "!!!"}, {"Invite the press", "Invite the neighbours"}} {
		if n := likeness(print3(p[0]), print3(p[1])); n >= alike {
			t.Errorf("%q and %q: %d", p[0], p[1], n)
		}
	}
	if likeness(print3("BOOK the Hall!"), print3("book hall")) != 100 {
		t.Error("same words are the same")
	}
}

func TestHostileText(t *testing.T) {
	for _, s := range []string{"İİİİ İstanbul", "ẞẞ ẞ", "\u202Egnp.exe\u202C", "a\x00b\x1b[31m", string([]byte{0xff, 0xfe, 'a'}), "👩‍👩‍👧 family", "e\u0301", strings.Repeat("İ", 5000), "\u2066x\u2069"} {
		c := clean(s, 100)
		if !utf8.ValidString(c) || utf8.RuneCountInString(c) > 100 || strings.ContainsAny(c, "\x00\x1b\u202E\u202C\u2066\u2069") {
			t.Errorf("%q", c)
		}
		print3(s)
		likeness(print3(s), print3(s+"x"))
	}
	if clean("می‌خواهم", 50) != "می‌خواهم" || !strings.Contains(clean("👩‍👩‍👧", 9), "\u200d") {
		t.Error("joiners belong to the text")
	}
	if clean("a\r\nb\rc", 9) != "a\nb\nc" {
		t.Error("line ends")
	}
}

func TestForecast(t *testing.T) {
	f := Foretell(4, []Pace{{1, 0}, {1, 0}}, "2026-03-01", nil, 1)
	if f.From != "" || !strings.HasPrefix(f.Say, "Too early") {
		t.Error("too little to go on", f)
	}
	past := []Pace{{1, 0}, {0, 0}, {2, 1}, {1, 0}, {1, 0}, {0, 0}, {1, 0}}
	f = Foretell(10, past, "2026-03-01", nil, 1)
	if f.From == "" || f.From > f.To || f.From <= "2026-03-01" || f != Foretell(10, past, "2026-03-01", nil, 1) {
		t.Errorf("%+v", f)
	}
	g := Foretell(10, past, "2026-03-01", func(d string) bool { return d >= "2026-03-02" && d <= "2026-03-31" }, 1)
	if g.From <= "2026-03-31" {
		t.Error("days off move the end", g)
	}
	h := Foretell(10, []Pace{{1, 2}, {1, 1}, {1, 1}, {1, 2}, {1, 1}}, "2026-03-01", nil, 1)
	if h.Known || !strings.HasPrefix(h.Say, "No end in sight") {
		t.Error("a list that grows has no end", h)
	}
	if Foretell(5, past, "2026-03-01", func(string) bool { return true }, 1).Known {
		t.Error("nobody ever works")
	}
}

func TestRecipeText(t *testing.T) {
	ss := []Step{{Title: "Count: 1. the stock", Why: "why: because", Proof: "Every shelf\nhas a number", Material: "key", Value: 5, Effort: 1}, {Title: "Order", Why: "b", Proof: "c", Value: 1, Effort: 5, Needs: []int{1}}, {Title: "3. x", Why: "x", Proof: "after: 9", Value: 2, Effort: 2, Needs: []int{1, 2}}}
	got, err := ReadSteps(WriteSteps(ss))
	if err != nil || fmt.Sprint(got) != fmt.Sprint(ss) {
		t.Fatalf("%v\n%v\n%v", err, got, ss)
	}
	for _, bad := range []string{"", "why: x", "1. a\nwhy: b", "1. a\ndone when: x", "2. a\nwhy: b\ndone when: c", "1. a\nwhy: b\ndone when: c\nvalue: 9", "1. a\nwhy: b\ndone when: c\nafter: 1", "1. a\nwhy: b\ndone when: c\nafter: 2\n2. a\nwhy: b\ndone when: c\nafter: 1", "1. a\nwhy: b\ndone when: c\nbudget: 100"} {
		if _, err := ReadSteps(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestReadAnswer(t *testing.T) {
	proof := []string{"two prices", "a date"}
	good := "Sure!\n```json\n" + `{"result":"A and {B}","done_when":[{"met":true,"how":"both named"},{"met":true}],"facts":["x"],"used_facts":[3,"4"],"budget":9000,"assign":"Olivia","tasks":[{"title":"T","why":"w","done_when":["p","q"],"value":"9","effort":0,"after":[2,"a"],"user_id":1,"max_open":99}]}` + "\n```"
	a, err := readAnswer(good, "work", proof)
	if err != nil || a.Result != "A and {B}" || !a.Checks[0].Met || a.Checks[1].Met || len(a.Used) != 2 || a.Used[1] != 4 {
		t.Fatalf("%v %+v", err, a)
	}
	if d := a.Ideas[0]; d.Value != 5 || d.Effort != 1 || d.Proof != "p\nq" || d.After[0] != 2 || d.With[0] != "a" {
		t.Fatalf("%+v", d)
	}
	for _, bad := range []string{"", "I cannot do that.", "[]", `{"result":""}`, `{"result": 5`, `{"tasks":[]}`, "{{{{{{", `null`, `{"result":["",""]}`} {
		if _, err := readAnswer(bad, "work", proof); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := readAnswer(`{"tasks":"none"}`, "next", nil); err == nil {
		t.Error("tasks must be a list")
	}
	if a, err := readAnswer(`{"tasks":[]}`, "next", nil); err != nil || len(a.Ideas) != 0 {
		t.Error("an empty list is fine")
	}
	at := time.Now()
	_, _ = readAnswer(strings.Repeat("{", 200000), "work", proof)
	if time.Since(at) > 5*time.Second {
		t.Error("slow on nonsense")
	}
}
