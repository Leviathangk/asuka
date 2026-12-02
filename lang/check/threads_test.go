package check

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/asuka/lang/syntax"
)

// A platform/http of serve's shape, and platform fns of both kinds: what
// threads.go's check keys on.
const fakeHTTP = `
pub struct Request {
  path: string
}

pub struct Reply {
  status: int = 200
  body: string = ""
}

pub struct Server {
  port: int
}

pub struct Router {
  routes: [async fn(Request) throws -> Reply] = []

  fn get(path: string, handler: async fn(Request) throws -> Reply) -> Router {
    var rs = routes
    rs.push(handler)
    return Router(routes: rs)
  }

  async fn handle(req: Request) throws -> Reply {
    for r in routes {
      return try await r(req)
    }
    return Reply(status: 404)
  }

  fn handler() -> async fn(Request) throws -> Reply {
    let r = self
    return async (req: Request) => try await r.handle(req)
  }
}

pub async fn serve(port: int, handler: async fn(Request) throws -> Reply, onError: (fn(Request, Error))? = none, workers: int = 1) throws -> Server = Server(port: port)

pub platform fn buzz()
pub anythread platform fn tick() -> int
pub pure platform fn twice(n: int) -> int

pub platform interface Keys {
  fn get(name: string) -> string
  async fn watch(name: string, changed: fn(string)) -> bool
}
`

// checkWith checks the root's source with a package of path made of
// pkgSrc, importable as import <path>.
func checkWith(t *testing.T, path, name, pkgSrc, root string) (*Program, []Diagnostic) {
	t.Helper()
	fset := syntax.NewFileSet()
	c := NewChecker(fset)
	var diags []Diagnostic
	parse := func(file, src string) *syntax.SourceFile {
		f, errs := syntax.ParseFile(fset, file, []byte(src))
		for _, e := range errs {
			diags = append(diags, FromSyntax(e))
		}
		return f
	}
	dep := c.CheckPackage(path, name, []*syntax.SourceFile{parse(name+".asuka", pkgSrc)}, nil)
	p := c.CheckPackage("", "main", []*syntax.SourceFile{parse("main.asuka", root)}, map[string]*Package{path: dep})
	prog := c.Program(p)
	diags = append(diags, prog.Diags...)
	uncoded(t, diags)
	return prog, diags
}

// expectMarked checks diags against the // ERROR "regexp" marks of src's
// lines, as TestErrors does.
func expectMarked(t *testing.T, src string, diags []Diagnostic) {
	t.Helper()
	re := regexp.MustCompile(`// ERROR "((?:[^"\\]|\\.)*)"`)
	want := map[int]*regexp.Regexp{}
	for i, line := range strings.Split(src, "\n") {
		if m := re.FindStringSubmatch(line); m != nil {
			pat, err := strconv.Unquote(`"` + m[1] + `"`)
			if err != nil {
				pat = m[1]
			}
			want[i+1] = regexp.MustCompile(pat)
		}
	}
	met := map[int]bool{}
	for _, d := range diags {
		if d.Pos.Filename != "main.asuka" {
			t.Errorf("unexpected: %s", d)
			continue
		}
		w := want[d.Pos.Line]
		if w == nil {
			t.Errorf("unexpected: %s", d)
			continue
		}
		if !w.MatchString(d.Msg) {
			t.Errorf("%s: want one matching %q", d, w)
			continue
		}
		met[d.Pos.Line] = true
	}
	for line, w := range want {
		if !met[line] {
			t.Errorf("main.asuka:%d: no error matching %q", line, w)
		}
	}
}

func TestServeWorkersHandler(t *testing.T) {
	src := `import platform/http

var hits = 0
state total = 0

struct User {
  id: int
}

store Session {
  state name = ""
}

fn bump() -> int {
  hits += 1
  return hits
}

fn readTotal() -> int = total
fn ring() { http.buzz() }
fn pureWork(n: int) -> int = http.twice(n) + http.tick()

fn api(users: [User]) -> http.Router = http.Router()
  .get("/a", async req => http.Reply(body: "{users.count()}"))

fn stateful() -> http.Router = http.Router()
  .get("/b", async req => http.Reply(body: "{readTotal()}"))

async fn named(req: http.Request) -> http.Reply = http.Reply(body: "{bump()}")
async fn fine(req: http.Request) -> http.Reply = http.Reply(body: "{pureWork(1)}")

async fn main() throws {
  let users = [User(id: 1)]
  var count = 0
  count = 2
  let session = Session()
  let r = http.Router()
    .get("/u", async req => http.Reply(body: "{users.count()}"))
    .get("/h", async req => http.Reply(body: "{bump()}"))
  let a = try await http.serve(1, r.handler(), workers: 4) // ERROR "with workers, serve runs the handler on threads of its own, and its closure \(line 39\) calls bump, which uses hits, a file's var"
  let b = try await http.serve(2, async req => http.Reply(body: "{count}"), workers: 2) // ERROR "its closure \(line 41\) uses count, a var the main thread may change"
  let c = try await http.serve(3, stateful().handler(), workers: 2) // ERROR "it's made by stateful, which makes a closure \(line 27\) that calls readTotal, which reads total, which is state"
  let d = try await http.serve(4, async req => { // ERROR "calls ring, which calls buzz, a platform fn the main thread runs"
    ring()
    return http.Reply()
  }, workers: 2)
  let e = try await http.serve(5, async req => http.Reply(body: session.name), workers: 2) // ERROR "its closure \(line 47\) reads name, Session.s, which is state"
  let f = try await http.serve(6, named, workers: 2) // ERROR "named calls bump, which uses hits"
  let g = try await http.serve(7, fine, onError: (req, err) => print(hits), workers: 2) // ERROR "runs onError on threads of its own, and its closure \(line 49\) uses hits, a file's var"
  let n = 3
  let h = try await http.serve(8, async req => http.Reply(body: "{total}"), workers: n) // ERROR "reads total, which is state"

  // Values, closures made of them, pure and anythread platform fns: fine.
  let ok1 = try await http.serve(10, api(users).handler(), workers: 4)
  let ok2 = try await http.serve(11, fine, workers: 4)
  let shared = http.Router().get("/x", async req => http.Reply(body: "{pureWork(users.count())}"))
  let ok3 = try await http.serve(12, shared.handler(), workers: 4)
  // One loop, the main thread's: anything goes.
  let ok4 = try await http.serve(13, r.handler())
  let ok5 = try await http.serve(14, async req => http.Reply(body: "{count} {total} {bump()}"), workers: 1)
  print(a, b, c, d, e, f, g, h, ok1, ok2, ok3, ok4, ok5)
}

async fn passOn(h: async fn(http.Request) throws -> http.Reply) throws {
  // A closure from elsewhere: the run time checks it as serve starts.
  let s = try await http.serve(20, h, workers: 2)
  print(s)
}
`
	_, diags := checkWith(t, "platform/http", "http", fakeHTTP, src)
	expectMarked(t, src, diags)
}

func TestServeWorkersPlatformInterface(t *testing.T) {
	src := `import platform/http

fn secret() throws -> string = try http.Keys().get("a")
async fn watching() throws -> bool = try await http.Keys().watch("a", s => print(s))

async fn main() throws {
  let keys = try http.Keys()
  // A platform object's calls, made from any loop: the main thread runs
  // them.
  let a = try await http.serve(1, async req => http.Reply(body: try keys.get("a")), workers: 2)
  let b = try await http.serve(2, async req => http.Reply(body: try secret()), workers: 2)
  // A callback, though, is the main thread's to call.
  let c = try await http.serve(3, async req => http.Reply(body: "{try await keys.watch("a", s => print(s))}"), workers: 2) // ERROR "its closure \\(line 13\\) calls Keys.watch, which gives the platform a callback, the main thread's .*: call it before serve"
  let d = try await http.serve(4, async req => http.Reply(body: "{try await watching()}"), workers: 2) // ERROR "calls watching, which calls Keys.watch"
  let e = try await http.serve(5, async req => http.Reply(body: "{try await watching()}"))
  print(a, b, c, d, e)
}
`
	_, diags := checkWith(t, "platform/http", "http", fakeHTTP, src)
	expectMarked(t, src, diags)
}

func TestSpawnAndWorkersCallPlatformFns(t *testing.T) {
	src := `import platform/http

fn ring() { http.buzz() }

worker Bell {
  pub fn chime() { // ERROR "worker Bell calls ring, which calls buzz, a platform fn the main thread runs"
    ring()
  }
  pub fn count() -> int = http.tick()
}

async fn main() {
  let a = await spawn { // ERROR "spawn calls buzz, a platform fn the main thread runs"
    http.buzz()
    return 1
  }
  let b = await spawn { // ERROR "spawn calls ring, which calls buzz"
    ring()
    return 2
  }
  let c = await spawn { http.tick() + http.twice(2) }
  print(a, b, c)
}
`
	_, diags := checkWith(t, "platform/http", "http", fakeHTTP, src)
	expectMarked(t, src, diags)
}

func TestFuncMainOnly(t *testing.T) {
	src := `import platform/http

var hits = 0

fn bump() { hits += 1 }
fn calm(n: int) -> int = n + http.tick()
fn ring() { http.buzz() }
fn maker() -> fn() = () => bump()

async fn main() {
  print(calm(1))
}
`
	prog, diags := checkWith(t, "platform/http", "http", fakeHTTP, src)
	for _, d := range diags {
		t.Error(d)
	}
	want := map[string]bool{"bump": true, "calm": false, "ring": true, "maker": true, "main": false}
	for _, f := range prog.Root.Funcs {
		w, ok := want[f.Name()]
		if !ok {
			continue
		}
		if got := f.Ctx.MainOnly(); got != w {
			t.Errorf("%s: MainOnly() = %v, want %v", f.Name(), got, w)
		}
	}
}
