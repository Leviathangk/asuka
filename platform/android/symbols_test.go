package android

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/asuka/internal/symbolscan"
)

var (
	symbolEntryRe = regexp.MustCompile(`"([^"]+)" to R\.drawable\.(asuka_sym_[a-z0-9_]+)`)
	pathDataRe    = regexp.MustCompile(`android:pathData="([^"]+)"`)
)

// symbolTable is Symbols.kt's table: SF Symbol name -> drawable.
func symbolTable(t *testing.T) map[string]string {
	t.Helper()
	kt, err := os.ReadFile(filepath.Join("asuka", "src", "main", "java", "dev", "asuka", "Symbols.kt"))
	if err != nil {
		t.Fatal(err)
	}
	table, _, _ := strings.Cut(string(kt), "symbolLabels")
	m := map[string]string{}
	for _, e := range symbolEntryRe.FindAllStringSubmatch(table, -1) {
		m[e[1]] = e[2]
	}
	if len(m) == 0 {
		t.Fatal("Symbols.kt: no symbols")
	}
	return m
}

// TestSymbolDrawablesInBox checks every symbol's drawable draws inside
// its viewport: Material's 960-unit box, y from -960 to 0, translated
// down by 960. A path in another box (the old icons' 24 units) draws as a
// speck outside the view, so the symbol shows nothing.
func TestSymbolDrawablesInBox(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range symbolTable(t) {
		if seen[d] {
			continue
		}
		seen[d] = true
		b, err := os.ReadFile(filepath.Join("asuka", "src", "main", "res", "drawable", d+".xml"))
		if err != nil {
			t.Error(err)
			continue
		}
		x := string(b)
		for _, attr := range []string{`android:viewportWidth="960"`, `android:viewportHeight="960"`, `android:translateY="960"`} {
			if !strings.Contains(x, attr) {
				t.Errorf("%s: no %s", d, attr)
			}
		}
		ms := pathDataRe.FindAllStringSubmatch(x, -1)
		if len(ms) == 0 {
			t.Errorf("%s: no path", d)
		}
		for _, m := range ms {
			minX, minY, maxX, maxY, err := pathBounds(m[1])
			if err != nil {
				t.Errorf("%s: %v", d, err)
				continue
			}
			const slack = 1
			if minX < -slack || maxX > 960+slack || minY < -960-slack || maxY > slack {
				t.Errorf("%s: its path spans x %g..%g, y %g..%g: outside Material's box (x 0..960, y -960..0)", d, minX, maxX, minY, maxY)
			}
			if maxX-minX < 96 && maxY-minY < 96 {
				t.Errorf("%s: its path spans %gx%g of 960 units: not drawn in Material's box", d, maxX-minX, maxY-minY)
			}
		}
	}
}

// pathBounds is the bounding box of an SVG path's points (the ends of its
// segments, which is enough to tell which box it was drawn in).
func pathBounds(d string) (minX, minY, maxX, maxY float64, err error) {
	minX, minY, maxX, maxY = 1e9, 1e9, -1e9, -1e9
	var x, y, sx, sy float64
	point := func(px, py float64) {
		x, y = px, py
		minX, maxX = min(minX, x), max(maxX, x)
		minY, maxY = min(minY, y), max(maxY, y)
	}
	i := 0
	skip := func() {
		for i < len(d) && (d[i] == ' ' || d[i] == ',' || d[i] == '\n' || d[i] == '\t') {
			i++
		}
	}
	number := func() (float64, bool) {
		skip()
		j := i
		if j < len(d) && (d[j] == '-' || d[j] == '+') {
			j++
		}
		dot := false
		digits := j
		for j < len(d) && (d[j] >= '0' && d[j] <= '9' || d[j] == '.' && !dot) {
			if d[j] == '.' {
				dot = true
			}
			j++
		}
		if j == digits {
			return 0, false
		}
		if j < len(d) && (d[j] == 'e' || d[j] == 'E') {
			j++
			if j < len(d) && (d[j] == '-' || d[j] == '+') {
				j++
			}
			for j < len(d) && d[j] >= '0' && d[j] <= '9' {
				j++
			}
		}
		v, err := strconv.ParseFloat(d[i:j], 64)
		if err != nil {
			return 0, false
		}
		i = j
		return v, true
	}
	flag := func() (float64, bool) {
		skip()
		if i < len(d) && (d[i] == '0' || d[i] == '1') {
			i++
			return float64(d[i-1] - '0'), true
		}
		return 0, false
	}
	args := map[byte]int{'M': 2, 'L': 2, 'H': 1, 'V': 1, 'C': 6, 'S': 4, 'Q': 4, 'T': 2, 'A': 7, 'Z': 0}
	var cmd byte
	for {
		skip()
		if i >= len(d) {
			break
		}
		if c := d[i]; c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' {
			cmd = c
			i++
		} else if cmd == 0 {
			return 0, 0, 0, 0, strconv.ErrSyntax
		}
		upper := cmd &^ 0x20
		n, ok := args[upper]
		if !ok {
			return 0, 0, 0, 0, strconv.ErrSyntax
		}
		rel := cmd != upper
		if n == 0 {
			x, y = sx, sy
			continue
		}
		v := make([]float64, n)
		for k := range v {
			var ok bool
			if upper == 'A' && (k == 3 || k == 4) {
				v[k], ok = flag()
			} else {
				v[k], ok = number()
			}
			if !ok {
				return 0, 0, 0, 0, strconv.ErrSyntax
			}
		}
		bx, by := 0.0, 0.0
		if rel {
			bx, by = x, y
		}
		switch upper {
		case 'H':
			point(bx+v[0], y)
		case 'V':
			point(x, by+v[0])
		default:
			point(bx+v[n-2], by+v[n-1])
		}
		if upper == 'M' {
			sx, sy = x, y
			// Pairs after a moveto are linetos.
			if rel {
				cmd = 'l'
			} else {
				cmd = 'L'
			}
		}
	}
	if minX > maxX {
		return 0, 0, 0, 0, strconv.ErrSyntax
	}
	return minX, minY, maxX, maxY, nil
}

func TestPathBounds(t *testing.T) {
	for _, c := range []struct {
		d                      string
		minX, minY, maxX, maxY float64
	}{
		{"M240-200h120v-240Z", 240, -440, 360, -200},
		{"m19 9-1.25-2.75L15 5Z", 15, 5, 19, 9},
		{"M10 10l5 5 5-5", 10, 10, 20, 15},
		{"M0-480q0-133 93.5-226.5T480-800", 0, -800, 480, -480},
		{"M100-100a50 50 0 0 1 100 0", 100, -100, 200, -100},
		{"M100-100a50 50 0 01100 0", 100, -100, 200, -100},
	} {
		minX, minY, maxX, maxY, err := pathBounds(c.d)
		if err != nil || minX != c.minX || minY != c.minY || maxX != c.maxX || maxY != c.maxY {
			t.Errorf("pathBounds(%q) = %g %g %g %g, %v; want %g %g %g %g", c.d, minX, minY, maxX, maxY, err, c.minX, c.minY, c.maxX, c.maxY)
		}
	}
}

// TestSymbolNamesUsed checks every symbol name the docs, the examples, the
// template and the std and platform packages use is one the Android host
// draws (and so the web and Linux hosts, whose tables are generated from
// its): a name outside its table shows nothing.
func TestSymbolNamesUsed(t *testing.T) {
	table := symbolTable(t)
	used, err := symbolscan.Used(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if len(used) < 50 {
		t.Fatalf("found only %d symbol names: is the scan broken?", len(used))
	}
	var missing []string
	for name, where := range used {
		if table[name] != "" || table[strings.TrimSuffix(name, ".fill")] != "" {
			continue
		}
		missing = append(missing, name+" ("+where[0]+")")
	}
	sort.Strings(missing)
	for _, m := range missing {
		t.Errorf("symbol %s: not in the Android host's table (platform/android/gen_symbols.go's symbols)", m)
	}
}

// TestSymbolsOnWindows checks every name the Windows host draws is one the
// Android host draws too (and so the web and Linux hosts): an app's symbol
// shows on all of them or on none.
func TestSymbolsOnWindows(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "windows", "src", "symbols.c"))
	if err != nil {
		t.Fatal(err)
	}
	names := regexp.MustCompile(`(?m)^\t\{"([^"]+)", 0x`).FindAllStringSubmatch(string(src), -1)
	if len(names) == 0 {
		t.Fatal("symbols.c: no symbols")
	}
	table := symbolTable(t)
	for _, m := range names {
		if table[m[1]] == "" && table[strings.TrimSuffix(m[1], ".fill")] == "" {
			t.Errorf("symbol %s: on Windows, not in the Android host's table (platform/android/gen_symbols.go's symbols)", m[1])
		}
	}
}
