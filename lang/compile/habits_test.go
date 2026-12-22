package compile

import "testing"

// What the hints for other languages' habits (lang/syntax/habits.go,
// lang/check/habits.go) say to write compiles. A hint that says
// something new has its example here.
func TestHabitHints(t *testing.T) {
	src := `import platform/clock
import platform/http
import std/json
import std/math

struct Point { x: int; y: int }
struct Todo { id: int; title: string }

store Cart {
  state items: [string] = []
}

component Hinted(todos: [Todo], price: float) {
  state count = 0
  state draft = ""
  state on = false
  let total = price * float(count)

  effect { print("{count}") }
  task { await sleep(1s); count = 1 }

  Column {
    gap: 8
    View { on press { count = 1 }; Text("Hi") { font: .title } }
    View { on longPress { count = 1 }; Text("Hi") }
    View { View { absolute: true } }
    View { grow: 1 }
    for todo in todos key todo.id { Text(todo.title) }
    Text("a") { font: .body }
    Text("a") { font: .title.bold() }
    Text("a") { font: Font(size: 18) }
    TextField { bind text: draft }
    Toggle { bind on: on }
    Text("{total} {Point(x: 1, y: 2).x}")
  }
}

pub fn area(width: float) -> float = width * width

async fn load(url: string) throws -> string {
  let r = try await http.get(url)
  let n: int = try json.decode("1")
  let xs = [1, 2]
  for i in 0..<n { print("{i}") }
  for x in xs { print("{x} items") }
  var left = xs
  left.removeWhere(x => x == 1)
  left.clear()
  do { try check() } catch e { print(e.message) }
  if n == 1 && !xs.isEmpty() || n != 2 { print("""a
b""") } else if n == 3 { print("{xs.count()}") }
  match n { 1 => print("one"); _ => print("more") }
  print("{clock.now().year()} {"3".toInt() ?? 0} {"3".toFloat() ?? 0} {json.encode(1)}")
  print("{math.round(1.5)} {min(1, 2)} {max(1, 2)} {abs(-1)}")
  return r.text()
}
fn check() throws {}
fn first<T>(xs: [T]) -> T? = xs.first()
app { Hinted([], 2) }
`
	if err := Files(map[string][]byte{"app.asuka": []byte(src)}, nil).Err(); err != nil {
		t.Error(err)
	}
}
