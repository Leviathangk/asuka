## The users API (../README.md), on basic-webserver: what ../go and
## ../asuka serve too. `PORT=8080 ./main`.
app [Context, program] {
	http: "https://github.com/roc-lang/http/releases/download/1.0.0/6ZUwqYhCS8PU9Mo6MF7oV82ET2o7KYb57CLKDq4cq4sS.tar.zst",
	pf: platform "https://github.com/roc-lang/basic-webserver/releases/download/0.22.0/BM2BUXA8mwbcoKPUfRV8cLtsUdnsSBPwjNLPRUJQAQ7Q.tar.zst",
	roc: "0.1.0",
}

import pf.Attribute
import pf.Env
import pf.Html
import pf.Server
import http.Response

User : { id : I64, name : Str, email : Str, age : I64, active : Bool, bio : Str }

NewUser : { name : Str, email : Str, age : I64 }

Context : List(User)

program = { init!, respond!, shutdown! }

init! : () => Try({ config : Server.Config, context : Context }, [Exit(I64)])
init! = || {
	port =
		match Env.var!("PORT") {
			Ok(p) =>
				match U16.from_str(p.display()) {
					Ok(n) => n
					Err(_) => 8080
				}
			Err(_) => 8080
		}
	config = Server.default_config
		.with_listen({ host: "127.0.0.1", port })
		.with_limits({ max_connections: 1024, max_handlers: 64, max_queued_handlers: 1024 })
	Ok({ config, context: make_users(1000) })
}

make_users : I64 -> List(User)
make_users = |n| {
	var $users = List.with_capacity(1000)
	var $i = 1
	while $i <= n {
		$users = $users.append({
			id: $i,
			name: "User ${$i.to_str()}",
			email: "user${$i.to_str()}@example.com",
			age: 18 + ($i * 7) % 60,
			active: $i % 3 != 0,
			bio: "Likes <b>tea</b> & \"code\" #${$i.to_str()}",
		})
		$i = $i + 1
	}
	$users
}

respond! : Server.Request, Context => Try(Server.Outcome, [ServerErr(Str)])
respond! = |req, users| {
	(path, query) =
		match req.target() {
			Resource({ raw_path, raw_query }) =>
				(
					raw_path,
					match raw_query {
						Present(q) => q
						Absent => ""
					},
				)
			_ => ("", "")
		}
	response =
		match (req.method(), Str.split_on(path, "/")) {
			(GET, ["", "health"]) => text_response(200, "ok")
			(GET, ["", "api", "users"]) => list_users(users, query)
			(POST, ["", "api", "users"]) => {
				body = req.body().with_limit(64 * 1024).read_all!() ? |err| ServerErr(Str.inspect(err))
				create_user(body)
			}
			(GET, ["", "api", "users", id]) =>
				match find_user(users, id) {
					Ok(user) => json_response(200, Json.to_str(user))
					Err(_) => not_found
				}
			(GET, ["", "users", id]) =>
				match find_user(users, id) {
					Ok(user) => html_response(user_page(users, user))
					Err(_) => not_found
				}
			_ => not_found
		}
	Ok(Server.respond(response))
}

find_user : List(User), Str -> Try(User, [NotFound])
find_user = |users, id_str|
	match I64.from_str(id_str) {
		Ok(id) if id >= 1 =>
			match users.get(I64.to_u64_wrap(id - 1)) {
				Ok(user) => Ok(user)
				Err(_) => Err(NotFound)
			}
		_ => Err(NotFound)
	}

## The query's value of name as an integer, or the default.
query_int : Str, Str, I64 -> I64
query_int = |query, name, default| {
	var $value = default
	for pair in Str.split_on(query, "&") {
		match Str.split_on(pair, "=") {
			[k, v] if k == name =>
				match I64.from_str(v) {
					Ok(n) => {
						$value = n
						break
					}
					Err(_) => {}
				}
			_ => {}
		}
	}
	$value
}

list_users : List(User), Str -> Response
list_users = |users, query| {
	min_age = query_int(query, "min_age", 0)
	offset = I64.max(query_int(query, "offset", 0), 0)
	limit = I64.min(I64.max(query_int(query, "limit", 20), 0), 100)
	matching = users.keep_if(|u| u.age >= min_age)
	page = matching.drop_first(I64.to_u64_wrap(offset)).take_first(I64.to_u64_wrap(limit))
	json_response(200, Json.to_str({ total: matching.len(), users: page }))
}

create_user : List(U8) -> Response
create_user = |body| {
	parsed : Try(NewUser, [InvalidJson(Str)])
	parsed =
		match Str.from_utf8(body) {
			Ok(text) => Json.parse(text)
			Err(_) => Err(InvalidJson("not UTF-8"))
		}
	match parsed {
		Ok(u) if !Str.is_empty(u.name) and Str.contains(u.email, "@") and u.age >= 0 and u.age <= 150 =>
			{
				created : User
				created = { id: 1001, name: u.name, email: u.email, age: u.age, active: Bool.True, bio: "" }
				json_response(201, Json.to_str(created))
			}
		_ => json_response(400, "{\"error\":\"invalid user\"}")
	}
}

user_page : List(User), User -> Str
user_page = |users, user| {
	var $related = List.with_capacity(10)
	var $k = 0
	while $k < 10 {
		other =
			match users.get(I64.to_u64_wrap((user.id + $k) % 1000)) {
				Ok(o) => o
				Err(_) => user
			}
		$related = $related.append(
			Html.li(
				[],
				[
					Html.a([Attribute.href("/users/${other.id.to_str()}")], [Html.text(other.name)]),
					Html.text(" (${other.age.to_str()})"),
				],
			),
		)
		$k = $k + 1
	}
	Html.render(
		Html.html(
			[],
			[
				Html.head([], [Html.title([], [Html.text(user.name)])]),
				Html.body(
					[],
					[
						Html.h1([], [Html.text(user.name)]),
						Html.p([], [Html.text(user.bio)]),
						Html.p([], [Html.text(user.email)]),
						Html.ul([], $related),
					],
				),
			],
		),
	)
}

not_found : Response
not_found = json_response(404, "{\"error\":\"not found\"}")

json_response : U16, Str -> Response
json_response = |status, body|
	Response.from_status(status)
		.with_headers([{ name: "Content-Type", value: "application/json" }])
		.with_body(Str.to_utf8(body))

html_response : Str -> Response
html_response = |body|
	Response.from_status(200)
		.with_headers([{ name: "Content-Type", value: "text/html; charset=utf-8" }])
		.with_body(Str.to_utf8(body))

text_response : U16, Str -> Response
text_response = |status, body|
	Response.from_status(status)
		.with_headers([{ name: "Content-Type", value: "text/plain; charset=utf-8" }])
		.with_body(Str.to_utf8(body))

shutdown! : Server.ShutdownReason, Context => Try({}, [Exit(I64)])
shutdown! = |_reason, _context| Ok({})
