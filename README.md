<p align="center"><img src="web/static/icon.svg" width="72" alt="Winnow logo"></p>
<h1 align="center">Winnow: BabyAGI alternative in Go</h1>
<p align="center">A self-hosted goal desk for teams, with a task list that grows from results and says why every task is on it.<br>Full source code: public site, user panel, team roles, billing, support desk and admin.</p>

![A goal with the size of its list over time, a forecast, proposals and the tasks in order](docs/screenshots/goal.jpg)

## What it does

BabyAGI became known for one idea: a goal, a task list, and a loop that does the next task, looks at the result, adds new tasks and puts them in order again. Winnow gives that idea to a team, with limits that hold and a list everybody can question.

- **Reasons**: every task says why it exists, which result or person caused it, what it needs and what “done” means. Without a reason and a proof it does not get on the list
- **An order you can check**: value, ease, waiting tasks and date add up to a score that is shown next to the task. The weights belong to the goal. Anyone who can edit may overrule a place, with a reason
- **People, the model, or both**: choose for each task. A connected model writes drafts and proposes what follows from a result
- **Proposals under control**: they wait for a yes, or enter by themselves up to a number you set. The same task is left out, a near-duplicate is shown next to its twin with the likeness in percent
- **Limits and stop rules**: open tasks, generations, model requests, end date, target reached, or “pause when three finished tasks in a row led to nothing new”
- **Results against their proof**: each point of “done when” is answered on its own. Results can be sent back with a remark, and a goal can demand a second person
- **Facts**: what a task taught you reaches later tasks with its origin. Correct a fact, and every result built on it is marked as doubtful until somebody decides
- **Family tree with replay**: see which result led to which task, and play back how the list grew and shrank
- **Tidy up**: suggestions to merge, drop or postpone, each with its reason. Nothing changes without your click
- **Forecast as a range**: from your actual pace and days off. It says so when it is too early, or when the list grows as fast as it shrinks
- **Hand-over**: offer tasks with a note. They change hands when the other person agrees
- **Weekly review**: what came, went, came back and was overruled, with a private note
- **Recipes**: turn a finished goal into steps and start the next one from them
- **Closed goals**: visible only to the people their lead has chosen, not even to the owner of the workspace

## Screenshots

| Family tree with replay | A draft waits for a check |
| --- | --- |
| ![Family tree](docs/screenshots/tree.jpg) | ![A task with its reason, proof, draft and score](docs/screenshots/task.jpg) |

| Facts and doubtful results | Weekly review |
| --- | --- |
| ![Facts](docs/screenshots/facts.jpg) | ![Weekly review](docs/screenshots/review.jpg) |

| My desk | Tidy up |
| --- | --- |
| ![Desk](docs/screenshots/desk.jpg) | ![A suggestion to merge two tasks](docs/screenshots/tidy.jpg) |

| Goal and limits | Recipe |
| --- | --- |
| ![Limits of a goal](docs/screenshots/limits.jpg) | ![A recipe with five steps](docs/screenshots/recipe.jpg) |

| Public site | Administration |
| --- | --- |
| ![Home page](docs/screenshots/home.jpg) | ![Administration](docs/screenshots/admin.jpg) |

<p align="center"><img src="docs/screenshots/mobile.jpg" width="260" alt="A goal on a phone"></p>

The repair café and all other demo content are invented. The drafts marked “The model” in the demo were written by hand, so that you can see that part without a connection.

## API example

Create a key under **API keys** and look up the number of a goal. In the demo, the repair café is goal 2:

```bash
curl "http://127.0.0.1:8080/api/v1/goals" \
  -H "Authorization: Bearer $API_KEY"
```

```bash
curl -X POST "http://127.0.0.1:8080/api/v1/goals/2/tasks" \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"title": "Borrow a tent for the queue outside", "why": "People wait in the rain on the opening day", "done_when": ["The tent is in the cellar"], "value": 3, "effort": 2}'
```

A task that looks like one on the list is answered with `409` and the number of its twin. Goals, tasks with every part of their score, and results are described under **Docs** in the running app.


## Business features in every workspace

| Area | What is included |
| --- | --- |
| Public site | Home, features, pricing, about, FAQ, blog, contact, status, API docs, terms, privacy, sitemap |
| Accounts | Sign-up, sign-in, password reset, device list, rate limits |
| Teams | Several workspaces per user, email invitations, seat limits |
| Billing | Plans with enforced limits, invoices, manual payment approval, Stripe Checkout with signed webhooks |
| Support | Ticket threads between customers and staff |
| API | REST API, scoped keys (read-only or read and write), 120 requests a minute per key |
| Data | Search, filters and CSV export in every module |
| Administration | Users, workspaces, invoices, support desk, messages, blog, email log, audit log, settings |
| Live updates | Notifications over server-sent events |

## Roles

| Role | Access |
| --- | --- |
| Owner | Everything in the workspace, including plan and payments |
| Manager | Team, API keys, model connection, activity log, all modules |
| Editor | Create and change records, start work |
| Viewer | Read and export |
| Support (platform) | Users and workspaces (read), tickets, contact messages |
| Administrator (platform) | The whole installation |

## Quick start

You need Go 1.27 or newer, or Docker.

```bash
git clone https://github.com/imranbru99/babyagi-alternative-source-code.git
cd babyagi-alternative-source-code
go run . -demo
```

Open http://127.0.0.1:8080 and sign in with `owner@demo.test` and `demo-pass-2026`. The same password works for `admin@`, `support@`, `manager@`, `editor@` and `viewer@demo.test`. The `-demo` flag is for local testing only.

### Production

```bash
cp .env.example .env
# set BASE_URL, ADMIN_EMAIL and ADMIN_PASSWORD in .env
docker compose up -d --build
```

Put a reverse proxy with HTTPS in front of port 8080 and set `TRUST_PROXY=true` in `.env`, so that limits count each visitor and not the proxy. The proxy has to add the visitor's address to `X-Forwarded-For`, and port 8080 should be reachable only through it. Back up the `data` volume: it holds the database and the encryption key.

## Connecting a language model

Winnow works without one. Order, duplicates, limits, stop rules, facts and doubts, forecast, tidy-up, review and recipes are plain rules on your server. Without a model there are no drafts and no proposals, and the app says so where they would appear.

With any OpenAI-compatible endpoint, each goal decides what the model does: nothing, drafts and proposals when somebody asks, or working through the list by itself within the limits.

- The model has no tools. It cannot look anything up, send anything, assign a person or change a limit. Tasks, results and facts are given to it as material, and only a fixed set of fields is read from its answer
- It can read public web pages that a person attached to a task. Their text is read once. Private addresses are always refused for this, also with `ALLOW_PRIVATE_NETWORK=true`
- One request at a time for each goal. A request that is out during a pause is not sent again. After a restart it is shown as unclear and is not repeated without a person
- An answer in the wrong form is kept with the task but not used
- What a model writes can be wrong. By default a person accepts each result. If a goal lets the model finish tasks alone, those results are marked as not read by a person
- Your goal, its open tasks and facts are sent to the provider you connect. Names and email addresses of members are not added, but texts are sent as you wrote them

Set it for the whole server with `LLM_BASE_URL`, `LLM_API_KEY` and `LLM_MODEL`, or per workspace under **Settings**. Keys are stored encrypted with AES-GCM.

To let workspaces use a model on a private address, set `ALLOW_PRIVATE_NETWORK=true`. It is off by default so that users cannot reach your internal network.

## Technology

- Go with the standard library HTTP server, router and templates
- SQLite in WAL mode through a pure Go driver, so there is no CGO and no separate database
- Server-rendered pages with a small amount of plain JavaScript, no front-end build step
- One binary with every template and asset embedded
- PBKDF2 password hashing, cross-origin request protection, content security policy, private-address blocking for outgoing requests

```
main.go              start-up and shutdown
internal/platform    accounts, roles, billing, support, administration, module engine
internal/agent       model client and network safety
internal/app         product modules
web                  templates, styles, scripts
```

Run the checks with `go vet ./... && go test ./...`.

## Known limits

- One server process per database. SQLite suits small and medium teams, not multi-server clusters.
- Paid plans last one month and are renewed by a new payment. There is no automatic card renewal.
- The Docker files are provided as a starting point and were not run in the release checks.
- Stripe and email need your own accounts and keys. Test them with your credentials before launch.
- The terms and privacy pages are templates and need legal review.

## License

[MIT](LICENSE)

Independent project. Not affiliated with, endorsed by or connected to BabyAGI or its author. BabyAGI is mentioned only to describe the kind of software. No code, design or content of it is used.

## Contact

Built and maintained by **Imran Ahmed**. For custom development, installation, integrations or a tailored version of this project:

- Contact: https://imrandev.bd/contact
- Website: https://imrandev.bd
- GitHub: https://github.com/imranbru99
