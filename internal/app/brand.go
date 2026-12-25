package app

import "github.com/imranbru99/babyagi-alternative-source-code/internal/platform"

// Brand is the product description used on every page.
var Brand = platform.Brand{
	Name: "Winnow", Tagline: "A goal, and a list that explains itself",
	Description: "Winnow is a self-hosted goal desk for teams. Every task says why it exists, which result caused it and when it is done. The order is calculated in the open, results lead to new tasks, and limits and stop rules keep the list from growing for ever.",
	Repo:        "https://github.com/imranbru99/babyagi-alternative-source-code",
	Features: []platform.Feature{
		{Icon: "list", Title: "Reasons, not just titles", Text: "A task states why it exists, which result or person caused it, what it needs and what “done” means. Without a reason it does not get on the list."},
		{Icon: "chart", Title: "An order you can check", Text: "Value, ease, waiting tasks and date add up to a score that is shown next to each task. Anyone can overrule the place, with a reason that everybody sees."},
		{Icon: "shield", Title: "Limits and stop rules", Text: "Open tasks, model requests, generations and an end date are limited for each goal. A goal pauses when results add nothing new or the target is reached."},
		{Icon: "check", Title: "Results against their proof", Text: "A task ends with a result that answers each point of “done when”. It can be sent back with a remark, and if you like somebody else has to check it."},
		{Icon: "share", Title: "The family tree of the list", Text: "See which result led to which task, and play back how the list grew and shrank from the first day."},
		{Icon: "layers", Title: "Duplicates and tidying up", Text: "Near-duplicates are found and shown next to each other. The tidy-up suggests what to merge, drop or postpone, and does nothing without a yes."},
		{Icon: "brain", Title: "Facts that can be corrected", Text: "What a task taught you is given to later tasks. Correct a fact, and every result built on it is marked as doubtful."},
		{Icon: "users", Title: "People, the model, or both", Text: "Decide for each task. With a model connected, drafts and new tasks are proposed; the goal says what waits for a yes and what may enter by itself."},
		{Icon: "clock", Title: "A forecast that admits doubt", Text: "The end is given as a range from your actual pace, days off included. When the list grows as fast as it shrinks, it says so."},
		{Icon: "bell", Title: "Hand-over and weekly review", Text: "Offer a task with a note about what is left; it changes hands when the other person agrees. Once a week, one page shows what came, went and came back."},
		{Icon: "book", Title: "Recipes from finished goals", Text: "Turn a goal that went well into a list of steps, edit it as plain text and start the next one from it."},
		{Icon: "code", Title: "Open to your own programs", Text: "Read lists with every score, add tasks and send results through the API. Export a goal as CSV or Markdown."},
	},
	FAQ: []platform.QA{
		{Q: "Do I need a language model?", A: "No. The order, duplicates, stop rules, forecast, facts, tidy-up, review and recipes are plain rules that run on your server. A model adds two things: drafts of results and proposals for new tasks. Any OpenAI-compatible service or a local one works."},
		{Q: "Can the list grow without end?", A: "No. Each goal has a highest number of open tasks, of generations and of model requests. Proposals that wait for a yes are limited too. If you turn on the stop rule, the goal pauses after a chosen number of results in a row that added nothing new."},
		{Q: "What can the model do on its own?", A: "It writes texts. It has no tools, no internet access and no way to change a limit, name a person or start anything. If a goal allows it, tasks marked for the model may be finished by the model against their stated proof. Such results are marked until a person has read them."},
		{Q: "Is a result of the model checked for truth?", A: "No. The rules check that every point of “done when” has an answer, not that the answer is right. That is why a person checks by default."},
		{Q: "What happens when I pause a goal while a request is out?", A: "Nothing new is sent. The answer that is on its way has probably been charged already, so it is kept and shown to you. It is not requested a second time, not even after a restart of the server."},
		{Q: "How reliable is the forecast?", A: "It repeats the days of the last four weeks in random order, 500 times, and shows the range in which 7 of 10 trials end. It cannot know about holidays you have not entered or about work nobody has written down."},
		{Q: "Who sees my goals?", A: "Everybody in the workspace, unless you close a goal and choose its people. Even managers do not see a closed goal they are not part of. If its lead leaves the workspace, the owner can open it so that the work is not lost."},
		{Q: "Is it connected to BabyAGI?", A: "No. Winnow is independent software built around a similar idea: a goal, a task list and a loop. It is not made or endorsed by the author of BabyAGI."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Handful", Blurb: "For trying it with a real goal.", Limits: map[string]int64{"goals": 3, "recipes": 3, "requests": 50, "seats": 3}, Perks: []string{"3 goals at a time", "50 model requests a month", "3 recipes", "3 seats"}},
		{Key: "team", Name: "Barn", Blurb: "For a team with several goals.", Price: 1900, Limits: map[string]int64{"goals": 30, "recipes": 60, "requests": 2000, "seats": 15}, Perks: []string{"30 goals at a time", "2,000 model requests a month", "60 recipes", "15 seats"}},
		{Key: "large", Name: "Harvest", Blurb: "For organisations.", Price: 6900, Limits: map[string]int64{"goals": -1, "recipes": -1, "requests": -1, "seats": -1}, Perks: []string{"Unlimited goals", "Unlimited model requests", "Unlimited recipes", "Unlimited seats"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/goals", Label: "Goals", Icon: "list", Min: "viewer"}, {Href: "/app/handover", Label: "Hand-over", Icon: "share", Min: "viewer"}, {Href: "/app/review", Label: "Weekly review", Icon: "clock", Min: "viewer"}, {Href: "/app/recipes", Label: "Recipes", Icon: "book", Min: "viewer"}, {Href: "/app/days_off", Label: "Days off", Icon: "home", Min: "viewer"},
	},
	Metrics: map[string]string{"requests": "model requests"},
	About: []string{
		"To winnow is to throw the harvest into the wind, so that the chaff blows away and the grain stays. A task list needs the same treatment.",
		"Lists usually grow in silence. Somebody adds a line, nobody remembers why, and in the end the list decides what the team does. In Winnow, each line carries its reason, its cause and its proof, and what no longer has a reason can go.",
	},
	DocsIntro: "Read goals with their calculated order, add tasks and send results from your own programs.",
}
