package app

import (
	"encoding/json"
	"fmt"

	"github.com/imranbru99/babyagi-alternative-source-code/internal/platform"
)

// play performs the demo as a small play: every line goes through the same functions as real work, on a clock that
// starts 26 days ago. So the history, the forecast and the family tree are the real thing.
type play struct {
	s     *service
	ws    int64
	clock int64
	goal  int64
	who   map[string]int64
	ids   map[int64]int64 // task number to id in the present goal
	err   error
}

func (p *play) at(daysAgo, hour int64) { p.clock = platform.Now() - daysAgo*86400 - 40000 + hour*3600 }

func (p *play) act(who string, fn func(*act) error) {
	if p.err != nil {
		return
	}
	p.err = p.s.change(p.who[who], func(db store) (Row, error) { return db.One("SELECT * FROM goals WHERE id=?", p.goal) }, func(x *act) error { return fn(x) })
	if p.err != nil {
		p.err = fmt.Errorf("demo, %s, goal %d: %w", who, p.goal, p.err)
	}
}

func (p *play) begin(who string, g Row) {
	if p.err != nil {
		return
	}
	g["workspace_id"], g["user_id"], g["created_at"] = p.ws, p.who[who], p.clock
	p.goal, p.err = p.s.a.DB.Insert("goals", g)
	p.ids = map[int64]int64{}
	p.act(who, func(x *act) error { return x.log(0, "started the goal", "", "", g.S("outcome")) })
}

func (p *play) add(who string, because int64, after, title, why, proof string, value, effort int64, set Row) {
	p.act(who, func(x *act) error {
		t := Row{"title": title, "why": why, "proof": proof, "value": value, "effort": effort, "origin": p.who[who], "status": open}
		if because > 0 {
			t["cause"], t["cause_task"] = "result", p.ids[because]
			t["depth"] = x.Int("SELECT depth+1 FROM tasks WHERE id=?", p.ids[because])
		}
		for k, v := range set {
			t[k] = v
		}
		id, err := x.insert(t, "added")
		if err != nil {
			return err
		}
		p.ids[t.I("n")] = id
		return x.waitFor(id, after)
	})
}

func (p *play) on(who string, n int64, fn func(*act, Row) error) {
	p.act(who, func(x *act) error {
		t, err := x.task(p.ids[n])
		if err != nil {
			return err
		}
		return fn(x, t)
	})
}

func (p *play) take(who string, n int64) {
	p.on(who, n, func(x *act, t Row) error { return x.take(t, "") })
}

func (p *play) finish(who string, n int64, body string, how []string, learnt []string, used ...string) {
	p.on(who, n, func(x *act, t Row) error {
		cs := []Check{}
		for i, l := range lines(t.S("proof")) {
			cs = append(cs, Check{l, true, how[i]})
		}
		_, err := x.deliver(t, body, cs, learnt, p.facts(x, used))
		return err
	})
}

func (p *play) facts(x *act, used []string) []int64 {
	ids := []int64{}
	for _, u := range used {
		ids = append(ids, x.Int("SELECT id FROM facts WHERE goal_id=? AND text=?", p.goal, u))
	}
	return ids
}

// model lets a prepared text take the way of a model's answer.
func (p *play) model(who string, n int64, kind string, a map[string]any) {
	p.on(who, n, func(x *act, t Row) error { return x.queue(kind, t) })
	if p.err != nil {
		return
	}
	j, err := p.s.a.DB.One("SELECT * FROM jobs WHERE goal_id=? AND status='waiting'", p.goal)
	if err != nil {
		p.err = err
		return
	}
	p.act("", func(x *act) error {
		if err := x.Run("UPDATE goals SET used_requests=used_requests+1 WHERE id=?", p.goal); err != nil {
			return err
		}
		return x.Run("UPDATE jobs SET status='running',paid=1,started_at=? WHERE id=?", p.clock, j.I("id"))
	})
	p.clock += 40
	b, _ := json.Marshal(a)
	if p.err == nil {
		p.err = p.s.finish(j, string(b), nil)
	}
	p.act("", func(x *act) error {
		ts, err := x.All("SELECT id,n FROM tasks WHERE goal_id=?", p.goal)
		for _, t := range ts {
			p.ids[t.I("n")] = t.I("id")
		}
		return err
	})
}

func (p *play) accept(who string, n int64) {
	p.on(who, n, func(x *act, t Row) error {
		r, err := x.One("SELECT * FROM results WHERE task_id=? AND status='sent'", t.I("id"))
		if err != nil {
			return err
		}
		return x.accept(t, r, "", 0)
	})
	p.act("", func(x *act) error {
		ts, err := x.All("SELECT id,n FROM tasks WHERE goal_id=?", p.goal)
		for _, t := range ts {
			p.ids[t.I("n")] = t.I("id")
		}
		return err
	})
}

func (p *play) yes(who string, ns ...int64) {
	for _, n := range ns {
		p.on(who, n, func(x *act, t Row) error { return x.yes(t) })
	}
}

func task(title, why, value, effort string, proof ...string) map[string]any {
	return map[string]any{"title": title, "why": why, "value": value, "effort": effort, "done_when": proof}
}

// Seed adds the demo records.
func Seed(a *platform.App, ws, owner int64) error {
	p := &play{who: map[string]int64{"olivia": owner}, ws: ws}
	p.s = newService(nil, a)
	p.s.now = func() int64 { return p.clock }
	for n, m := range map[string]string{"mahin": "manager", "elena": "editor"} {
		p.who[n] = a.DB.Int("SELECT id FROM users WHERE email=?", m+"@demo.test")
	}
	today := dayOf(platform.Now(), zone("UTC"))
	for _, d := range []Row{{"name": "Library closed for stocktaking", "first_day": addDays(today, -12), "last_day": addDays(today, -11)}, {"name": "Long weekend", "first_day": addDays(today, 9), "last_day": addDays(today, 12)}} {
		d["workspace_id"], d["created_by"], d["created_at"] = ws, owner, platform.Now()-26*86400
		if _, err := a.DB.Insert("days_off", d); err != nil {
			return err
		}
	}
	p.newsletter()
	p.cafe(today)
	p.forms()
	p.move()
	if p.err != nil {
		return p.err
	}
	if _, err := a.DB.Run("INSERT INTO week_notes(workspace_id,user_id,week,body,updated_at) VALUES(?,?,?,?,?)", ws, owner, monday(today), "The rota is the thing that can go wrong. Ask Mahin on Monday whether every Saturday in the first two months has three menders.", platform.Now()); err != nil {
		return err
	}
	// what happened during the play is no news
	if _, err := a.DB.Run("DELETE FROM notifications"); err != nil {
		return err
	}
	a.Notify(owner, "Elena Editor asks you to take over #15 “Borrow two cable reels with their own fuse”", "/app/handover")
	a.Notify(owner, "The model has a draft for #13 “Write a liability note for visitors”", fmt.Sprintf("/app/goals/%d", a.DB.Int("SELECT id FROM goals WHERE workspace_id=? AND title LIKE 'Repair%'", ws)))
	a.Meter(ws, "requests", 3)
	for _, x := range posts {
		if _, err := a.DB.Insert("posts", Row{"slug": x[0], "title": x[1], "summary": x[2], "body": x[3], "created_at": platform.Now() - 5*86400}); err != nil {
			return err
		}
	}
	return nil
}

func (p *play) newsletter() {
	p.at(26, 0)
	p.begin("mahin", Row{"title": "Autumn newsletter", "outcome": "Every member has had a newsletter by post or email, and nobody got it twice.", "model": "off", "max_open": 12, "stop_measure": 0})
	p.add("mahin", 0, "", "Collect the topics", "Last time two groups were forgotten", "Every group has answered", 4, 2, nil)
	p.add("mahin", 0, "1", "Write the texts", "Somebody has to put them into one voice", "Four texts of at most 200 words", 5, 4, nil)
	p.add("mahin", 0, "", "Clean the address list", "41 letters came back in spring", "No address appears twice\nReturned letters are marked", 4, 3, nil)
	p.add("mahin", 0, "2", "Have the texts read by a second person", "The spring issue had a wrong date on page one", "Every date and name was compared with its source", 5, 1, nil)
	p.add("mahin", 0, "3, 4", "Send it", "That is what it is for", "Letters are at the post office\nEmails are sent", 5, 2, nil)
	p.at(24, 2)
	p.take("elena", 1)
	p.finish("elena", 1, "Choir, chess, garden and library answered. The chess club has nothing new.", []string{"Four mails"}, []string{"The chess club wants to be asked again in January"})
	p.at(22, 1)
	p.take("mahin", 3)
	p.finish("mahin", 3, "318 addresses, 27 fewer than in spring.", []string{"Sorted by street and compared", "41 marked, 14 of them corrected"}, []string{"318 addresses, 204 of them want email"})
	p.at(20, 3)
	p.take("elena", 2)
	p.finish("elena", 2, "Four texts, 180 words on average.", []string{"Counted"}, nil)
	p.at(19, 1)
	p.take("olivia", 4)
	p.finish("olivia", 4, "Two dates were wrong and are corrected.", []string{"Compared with the calendar and the member list"}, nil)
	p.at(17, 4)
	p.take("mahin", 5)
	p.finish("mahin", 5, "114 letters and 204 emails.", []string{"Receipt is in the folder", "Three came back"}, nil)
	p.act("mahin", func(x *act) error {
		x.g["status"] = "finished"
		if err := x.Run("UPDATE goals SET status='finished',verdict='Sent to 318 members. Reading it a second time saved us from two wrong dates.',closed_at=? WHERE id=?", p.clock, p.goal); err != nil {
			return err
		}
		if err := x.log(0, "finished the goal", "", "", "Sent to 318 members."); err != nil {
			return err
		}
		steps := WriteSteps([]Step{{Title: "Collect the topics", Why: "Last time two groups were forgotten", Proof: "Every group has answered", Value: 4, Effort: 2}, {Title: "Write the texts", Why: "Somebody has to put them into one voice", Proof: "Four texts of at most 200 words", Value: 5, Effort: 4, Needs: []int{1}}, {Title: "Clean the address list", Why: "Letters come back when nobody does it", Proof: "No address appears twice\nReturned letters are marked", Value: 4, Effort: 3}, {Title: "Have the texts read by a second person", Why: "It has found a wrong date every time", Proof: "Every date and name was compared with its source", Value: 5, Effort: 1, Needs: []int{2}}, {Title: "Send it", Why: "That is what it is for", Proof: "Letters are at the post office\nEmails are sent", Value: 5, Effort: 2, Needs: []int{3, 4}}})
		_, err := x.Insert("recipes", Row{"workspace_id": p.ws, "created_by": p.who["mahin"], "created_at": p.clock, "updated_at": p.clock, "name": "Newsletter for members", "purpose": "Four times a year, start five weeks before", "outcome": "Every member has had a newsletter by post or email, and nobody got it twice.", "steps": steps})
		return err
	})
}

func (p *play) cafe(today string) {
	p.at(25, 0)
	p.begin("olivia", Row{"title": "Repair café opens in the library", "outcome": "On two Saturdays a month, visitors can bring broken things to the reading room and leave with most of them working.", "background": "We are eleven volunteers. The library gives the room for free as long as it stays tidy. There is a budget of 300 euros.", "measure": "menders who have signed up", "m_from": 0.0, "m_to": 12.0, "m_now": 0.0, "model": "ask", "max_open": 14, "max_requests": 30, "max_depth": 4, "ends_on": addDays(today, 45), "stop_dry": 5})
	p.add("olivia", 0, "", "Get a room on Saturdays", "Without a room there is no date, and without a date nobody signs up", "The room is promised in writing\nThe hours are known", 5, 2, nil)
	p.add("olivia", 0, "", "Find out which insurance covers repairs", "If a repaired toaster burns, somebody asks who pays", "We know who is insured\nWe know what is not", 5, 3, Row{"doer": "both"})
	p.add("olivia", 0, "", "Invite the first menders", "Eleven volunteers are not eleven menders", "Six people said yes", 5, 3, nil)
	p.add("olivia", 0, "", "List the tools we own", "We should not buy what is in somebody’s cellar", "Every tool has an owner in the list", 3, 2, nil)
	p.add("olivia", 0, "1", "Plan how a Saturday runs", "Visitors should know what happens after they come in", "One page from arrival to goodbye", 4, 3, nil)
	p.add("olivia", 0, "", "Print a sign for the street", "The entrance is on the back of the building", "The sign can be read from the bus stop", 2, 2, nil)
	p.add("olivia", 0, "3", "Make a rota for the first two months", "Three menders each Saturday, or the queue is too long", "Every Saturday has three names\nEverybody has confirmed", 5, 3, Row{"due": addDays(today, 6)})
	p.add("olivia", 0, "", "Set up a booking form", "So that not everybody comes at ten", "A booking arrives by email", 3, 4, nil)
	p.add("olivia", 0, "5, 7", "Announce the opening day", "People need two weeks’ notice", "It is in the library’s programme\nThe local paper has it", 5, 2, Row{"due": addDays(today, 12)})
	p.at(24, 3)
	p.take("olivia", 1)
	p.at(22, 0)
	p.finish("olivia", 1, "The head of the library agrees. We get the reading room twice a month, starting whenever we like.", []string{"Mail from the library", "10:00 to 14:00"}, []string{"The reading room is ours from 10:00 to 14:00", "The reading room has four power sockets"})
	p.add("olivia", 1, "", "Ask the caretaker about the sockets", "Four sockets are few for six soldering irons", "We know how many devices can run at once", 4, 1, nil)
	p.at(21, 2)
	p.take("elena", 4)
	p.at(20, 1)
	p.finish("elena", 4, "31 tools from seven people. We have three soldering irons, but no solder and hardly any small screws.", []string{"Table with names in the shared folder"}, []string{"We own three soldering irons"})
	p.add("elena", 4, "", "Buy solder and small screws", "The list shows that we have neither", "A box with labels stands in the cupboard\nThe receipt is with Olivia", 3, 1, nil)
	p.at(19, 0)
	p.take("mahin", 3)
	p.model("olivia", 2, "work", map[string]any{"result": "Two questions have to be kept apart: injuries of the volunteers, and damage caused by a repaired thing.\n\nMany cities insure volunteers against accidents. Whether ours does is not in the material, so somebody has to ask.\n\nDamage by a repaired device is usually not covered by such a policy. Repair cafés therefore ask visitors to sign a short note before the repair begins.", "done_when": []any{map[string]any{"met": true, "how": "The volunteers may be insured by the city; this has to be asked"}, map[string]any{"met": true, "how": "Damage by repaired things is usually not covered"}}, "used_facts": []any{}, "facts": []string{"Damage by a repaired device is usually not covered by a volunteer insurance"}, "tasks": []any{task("Ask the city about its volunteer insurance", "The draft could only say that many cities have one", "5", "1", "An answer in writing", "We know from which day it counts"), task("Write a liability note for visitors", "Damage by repaired things is usually not insured", "4", "2", "It fits on half a page", "A visitor can sign it in one minute")}})
	p.at(18, 1)
	p.accept("olivia", 2)
	p.at(17, 2)
	p.yes("olivia", 12)
	p.finish("mahin", 3, "Seven people said yes: three for electrics, two for bicycles, one for clocks, one for wood.", []string{"Seven names in the list"}, []string{"Most menders can only come every second Saturday"})
	p.measure("mahin", 7, "Nobody for textiles yet")
	p.add("mahin", 3, "", "Find somebody who can sew", "Seven menders, and nobody for zips and hems, which people ask for most", "Two people who can use a sewing machine", 4, 3, nil)
	p.at(15, 0)
	p.take("elena", 10)
	p.finish("elena", 10, "All four sockets hang on one fuse of 16 ampere. Three soldering irons and a kettle are the limit.", []string{"Three irons and one kettle"}, []string{"All sockets share one fuse of 16 ampere"}, "The reading room has four power sockets")
	p.add("elena", 10, "", "Borrow two cable reels with their own fuse", "One blown fuse would leave the whole reading room in the dark", "Two reels are in the cupboard", 4, 2, nil)
	p.at(14, 2)
	p.take("olivia", 12)
	p.at(13, 1)
	p.finish("olivia", 12, "The city insures volunteers from the day we hand in the list of names. Things that were repaired are not insured.", []string{"Mail of the volunteer office", "The day after the list arrives"}, []string{"The city insures volunteers once it has a list of names"}, "Damage by a repaired device is usually not covered by a volunteer insurance")
	p.yes("olivia", 13)
	p.add("olivia", 12, "7", "Send the list of names to the city", "The insurance begins only when they have it", "The city has confirmed that it arrived", 5, 1, nil)
	p.at(9, 3)
	p.take("elena", 11)
	p.finish("elena", 11, "Solder, 200 screws and a box with twelve compartments for 34 euros.", []string{"Second shelf on the left", "Handed over"}, nil)
	p.at(8, 1)
	p.take("olivia", 5)
	p.finish("olivia", 5, "Arrival and note at the door, a number, repair at one of four tables, coffee while waiting. The last thing is taken in at 13:15 so that we can close at 14:00.", []string{"One page, pinned to the board"}, nil, "The reading room is ours from 10:00 to 14:00")
	p.at(7, 2)
	p.on("olivia", 6, func(x *act, t Row) error { return x.drop(t, "The library puts us on its own board at the bus stop") })
	p.on("mahin", 8, func(x *act, t Row) error {
		return x.postpone(t, addDays(today, 30), "First we want to see how many people come without one")
	})
	p.add("olivia", 5, "", "Buy numbers for the queue", "The plan for the day begins with a number at the door", "A roll of numbers is in the box", 3, 1, nil)
	p.add("olivia", 5, "", "Ask who makes the coffee", "The plan promises coffee while people wait", "A name for each Saturday", 2, 1, nil)
	p.at(5, 0)
	p.measure("mahin", 8, "A clockmaker joined")
	p.take("mahin", 7)
	p.at(4, 1)
	p.model("mahin", 3, "next", map[string]any{"tasks": []any{task("Write liability notes for visitors and menders", "Menders ask who is responsible", "3", "2", "A note exists"), task("Ask a second-hand shop for spare parts", "Two of the menders work on bicycles, and old bicycles are the cheapest source of parts", "3", "2", "One shop has agreed to put parts aside"), task("Show two menders how to test a device for safety", "Three people repair electrics, and nobody is named who checks the device before it goes home", "5", "3", "Two people can use the tester", "The test is a step on the page for the day")}})
	p.at(3, 2)
	p.on("mahin", 14, func(x *act, t Row) error {
		if err := x.set(t.I("id"), Row{"place": 1, "place_why": "The sewing teacher goes away for three months on Monday", "place_by": x.uid, "placed_at": p.clock}); err != nil {
			return err
		}
		return x.log(t.I("id"), "moved to place 1", "", "", "The sewing teacher goes away for three months on Monday")
	})
	p.take("elena", 15)
	p.at(2, 1)
	p.act("olivia", func(x *act) error {
		id := p.facts(x, []string{"The reading room is ours from 10:00 to 14:00"})[0]
		const now, why = "The reading room is ours from 10:00 to 13:00", "The cleaners come at 13:00, says the caretaker"
		if err := x.Run("UPDATE facts SET status='corrected',why=? WHERE id=?", why, id); err != nil {
			return err
		}
		if _, err := x.Insert("facts", Row{"goal_id": p.goal, "task_id": p.ids[1], "user_id": x.uid, "text": now, "old_id": id, "why": why, "created_at": p.clock}); err != nil {
			return err
		}
		if err := x.log(p.ids[1], "corrected a fact", "", "", "“The reading room is ours from 10:00 to 14:00” is now “"+now+"”. "+why); err != nil {
			return err
		}
		_, err := x.spread(id, "“The reading room is ours from 10:00 to 14:00” is now “"+now+"”. "+why)
		return err
	})
	p.model("olivia", 13, "work", map[string]any{"result": "Before we repair your things\n\nWe are volunteers. We do our best, but we cannot promise that a repair works or lasts. You decide whether you use the thing afterwards. Damage caused by a repaired thing is not insured, neither by the city nor by us.\n\nName, date, signature", "done_when": []any{map[string]any{"met": true, "how": "57 words and one line to sign"}, map[string]any{"met": true, "how": "Four short sentences"}}, "facts": []string{}, "tasks": []any{task("Have the liability note read by a lawyer", "The text limits what people can claim, and the model cannot judge whether that is allowed here", "4", "2", "A written opinion")}})
	p.take("olivia", 18)
	p.at(1, 1)
	p.take("elena", 17)
	p.finish("elena", 17, "A roll with 500 numbers for 6 euros. It lies in the box with the screws.", []string{"Second shelf on the left"}, nil)
	p.at(1, 2)
	p.act("elena", func(x *act) error {
		if _, err := x.Insert("handovers", Row{"task_id": p.ids[15], "from_id": x.uid, "to_id": p.who["olivia"], "note": "The fire brigade lends reels, but only to somebody who can collect them by car. I have written to them; the contact is in the folder. Left to do: drive there on Thursday between 16:00 and 18:00.", "created_at": p.clock}); err != nil {
			return err
		}
		return x.log(p.ids[15], "asked Olivia Owner to take it over", "", "", "Has to be collected by car.")
	})
	p.act("mahin", func(x *act) error {
		_, err := x.Insert("remarks", Row{"task_id": p.ids[7], "user_id": x.uid, "body": "Five of eight have answered. I wait for the two bicycle people before I fill the second month.", "created_at": p.clock})
		return err
	})
}

func (p *play) measure(who string, v float64, note string) {
	p.act(who, func(x *act) error {
		if _, err := x.Insert("measures", Row{"goal_id": p.goal, "user_id": x.uid, "value": v, "note": note, "created_at": p.clock}); err != nil {
			return err
		}
		x.g["m_now"] = v
		if err := x.Run("UPDATE goals SET m_now=? WHERE id=?", v, p.goal); err != nil {
			return err
		}
		return x.log(0, "measured", "", "", num(v)+" "+x.g.S("measure")+". "+note)
	})
}

func (p *play) forms() {
	p.at(16, 0)
	p.begin("elena", Row{"title": "Fewer paper forms at the front desk", "outcome": "Of the nine paper forms at the front desk, at most three are left, and nobody misses the others.", "measure": "paper forms", "m_from": 9.0, "m_to": 3.0, "m_now": 9.0, "model": "off", "stop_dry": 3, "max_open": 8})
	p.add("elena", 0, "", "Count how often each form is used", "We argue about forms that nobody has asked for in a year", "A number for each of the nine forms", 5, 2, nil)
	p.add("elena", 0, "1", "Drop the forms nobody uses", "They cost space and somebody has to explain them", "The forms are gone from the shelf", 4, 1, nil)
	p.add("elena", 0, "1", "Put the key list online", "Two people keep two lists", "Only one list is left", 4, 3, nil)
	p.add("elena", 0, "", "Ask the auditors which forms they need", "Two forms may be required", "An answer for each form", 3, 2, nil)
	p.at(14, 1)
	p.take("elena", 1)
	p.finish("elena", 1, "Four of the nine were not used once this year.", []string{"Table on the board"}, []string{"Four forms were not used once this year"})
	p.at(10, 1)
	p.take("elena", 2)
	p.finish("elena", 2, "Four forms are gone.", []string{"The shelf is half empty"}, nil, "Four forms were not used once this year")
	p.measure("elena", 5, "")
	p.at(6, 2)
	p.take("elena", 3)
	p.finish("elena", 3, "The key list is a shared table now. The paper list is in the archive.", []string{"The old one is in the archive"}, nil)
	p.at(6, 3)
	p.measure("elena", 4, "")
}

// move is a goal that only its lead can see, not even the owner of the workspace.
func (p *play) move() {
	p.at(5, 0)
	p.begin("mahin", Row{"title": "Talk about a smaller office", "outcome": "We know what a move would save and what it would break, before anybody is worried.", "private": 1, "model": "off"})
	p.add("mahin", 0, "", "Read the notice period in the lease", "Everything else depends on this date", "The date is known", 5, 1, nil)
	p.at(4, 0)
	p.take("mahin", 1)
	p.finish("mahin", 1, "Six months to the end of a quarter.", []string{"Paragraph 4 of the lease"}, []string{"The lease can be ended six months before the end of a quarter"})
}

var posts = [][4]string{
	{"write-down-why", "Write down why, not only what", "A task without a reason is the hardest one to get rid of.",
		"Most task lists record what has to be done. Few record why. That works for a week. After a month, nobody remembers who wanted the brochure translated, and because nobody remembers, nobody dares to remove it.\n\nA reason of one sentence changes that. “Two of the five partners asked for it in April” can be checked. If the partners have left, the task can go. “It would be nice” is also a reason, and it shows at once that the task may wait.\n\nTry it with the list you have now. Take the ten oldest tasks and write behind each what would go wrong without it. In our experience you will not find an answer for some of them, and those are the ones you can drop today.\n\nThe same goes for the end of a task. “Look into insurance” is never finished. “We know who is insured, and what is not” is finished on the day somebody can answer both questions. Whoever writes the task should also write that sentence, because later everybody has a different idea of what was meant."},
	{"stop-rules-for-task-lists", "When should a goal stop?", "Three simple rules that end a goal before it turns into a habit.",
		"Goals rarely end with a decision. They fade. Somebody still adds a task now and then, the meeting stays in the calendar, and half a year later it is not clear whether the goal was reached, given up or forgotten.\n\nIt helps to agree on the end at the beginning. Three rules are enough for most goals.\n\nThe first is the target. If the goal has a number, write down which value is good enough, and stop when it is there. More is a new goal and deserves its own decision.\n\nThe second is the date. Not a deadline to be afraid of, but the day on which you look at the goal again, whatever its state.\n\nThe third is the one people forget: stop when nothing new comes up. As long as results lead to new tasks, you are still learning what the goal needs. If three or four results in a row lead to nothing new, you have probably understood it. What is left on the list is work, not discovery, and you can say when it will be over.\n\nNone of these rules should end a goal by itself. They should pause it and ask. The answer is often “go on”, but then somebody has said it."},
}
