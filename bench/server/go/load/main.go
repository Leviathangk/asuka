// Command load drives the users API (../README.md): c keep-alive
// connections, each sending a request and reading its answer, one
// after another, for d after a warm-up. The requests are a weighted mix
// of the API's endpoints (-mix), drawn from a fixed seed so every
// server gets the same sequence. With -pid it reads the server's CPU
// time and memory from /proc over the measured window. It prints one
// JSON object.
//
//	go run ./load (from ../go) -url http://127.0.0.1:8080 -c 64 -d 10s -mix user=35,list=25,create=20,page=20 -pid 1234
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type kind struct {
	name   string
	status int
	reqs   [][]byte
}

func makeKinds(host string) map[string]*kind {
	r := rand.New(rand.NewPCG(1, 2))
	get := func(path string) []byte {
		return []byte("GET " + path + " HTTP/1.1\r\nHost: " + host + "\r\nUser-Agent: load\r\nAccept: */*\r\n\r\n")
	}
	post := func(path, body string) []byte {
		return []byte("POST " + path + " HTTP/1.1\r\nHost: " + host + "\r\nUser-Agent: load\r\nAccept: */*\r\nContent-Type: application/json\r\nContent-Length: " + strconv.Itoa(len(body)) + "\r\n\r\n" + body)
	}
	ks := map[string]*kind{
		"health": {name: "health", status: 200},
		"user":   {name: "user", status: 200},
		"list":   {name: "list", status: 200},
		"create": {name: "create", status: 201},
		"page":   {name: "page", status: 200},
	}
	const n = 4096
	for i := 0; i < n; i++ {
		ks["health"].reqs = append(ks["health"].reqs, get("/health"))
		ks["user"].reqs = append(ks["user"].reqs, get(fmt.Sprintf("/api/users/%d", 1+r.IntN(1000))))
		ks["list"].reqs = append(ks["list"].reqs, get(fmt.Sprintf("/api/users?min_age=%d&offset=%d&limit=20", 18+r.IntN(40), r.IntN(200))))
		body := fmt.Sprintf(`{"name":"Person %d","email":"person%d@example.com","age":%d}`, i, i, r.IntN(100))
		ks["create"].reqs = append(ks["create"].reqs, post("/api/users", body))
		ks["page"].reqs = append(ks["page"].reqs, get(fmt.Sprintf("/users/%d", 1+r.IntN(1000))))
	}
	return ks
}

// procStat is a process's CPU time (user+system, in clock ticks) and
// its resident and peak resident memory (KiB).
func procStat(pid int) (ticks int64, rss, hwm int64) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err == nil {
		f := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+2:]))
		u, _ := strconv.ParseInt(f[11], 10, 64)
		s, _ := strconv.ParseInt(f[12], 10, 64)
		ticks = u + s
	}
	b, err = os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Fields(l)
			if len(f) >= 2 && f[0] == "VmRSS:" {
				rss, _ = strconv.ParseInt(f[1], 10, 64)
			}
			if len(f) >= 2 && f[0] == "VmHWM:" {
				hwm, _ = strconv.ParseInt(f[1], 10, 64)
			}
		}
	}
	return
}

type stats struct {
	Requests int     `json:"requests"`
	RPS      float64 `json:"rps"`
	P50us    float64 `json:"p50_us"`
	P90us    float64 `json:"p90_us"`
	P99us    float64 `json:"p99_us"`
	MaxUs    float64 `json:"max_us"`
}

func summarize(lat []time.Duration, secs float64) stats {
	slices.Sort(lat)
	q := func(p float64) float64 {
		if len(lat) == 0 {
			return 0
		}
		return float64(lat[min(len(lat)-1, int(p*float64(len(lat))))].Microseconds())
	}
	s := stats{Requests: len(lat), RPS: float64(len(lat)) / secs, P50us: q(0.5), P90us: q(0.9), P99us: q(0.99)}
	if len(lat) > 0 {
		s.MaxUs = float64(lat[len(lat)-1].Microseconds())
	}
	return s
}

func main() {
	base := flag.String("url", "http://127.0.0.1:8080", "the server")
	conns := flag.Int("c", 64, "connections")
	dur := flag.Duration("d", 10*time.Second, "how long to measure")
	warm := flag.Duration("warm", 2*time.Second, "a warm-up first, not counted")
	mix := flag.String("mix", "user=35,list=25,create=20,page=20", "kind=weight,...")
	pid := flag.Int("pid", 0, "the server's process, for its CPU time and memory")
	flag.Parse()
	u, err := url.Parse(*base)
	if err != nil {
		panic(err)
	}
	kinds := makeKinds(u.Host)
	var table []*kind // one entry per weight unit
	for _, part := range strings.Split(*mix, ",") {
		name, w, _ := strings.Cut(part, "=")
		k := kinds[name]
		if k == nil {
			panic("no kind " + name)
		}
		n := 1
		if w != "" {
			n, _ = strconv.Atoi(w)
		}
		for range n {
			table = append(table, k)
		}
	}

	var mu sync.Mutex
	lat := map[string][]time.Duration{}
	errs := 0
	var firstErr string
	start := time.Now()
	measureFrom := start.Add(*warm)
	end := measureFrom.Add(*dur)
	var t0 int64
	if *pid != 0 {
		go func() {
			time.Sleep(time.Until(measureFrom))
			mu.Lock()
			t0, _, _ = procStat(*pid)
			mu.Unlock()
		}()
	}
	var wg sync.WaitGroup
	for i := 0; i < *conns; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r := rand.New(rand.NewPCG(uint64(i), 7))
			mine := map[string][]time.Duration{}
			fail := func(msg string) {
				mu.Lock()
				errs++
				if firstErr == "" {
					firstErr = msg
				}
				mu.Unlock()
			}
			c, err := net.Dial("tcp", u.Host)
			if err != nil {
				fail(err.Error())
				return
			}
			defer c.Close()
			br := bufio.NewReaderSize(c, 64<<10)
			for {
				t := time.Now()
				if t.After(end) {
					break
				}
				k := table[r.IntN(len(table))]
				req := k.reqs[r.IntN(len(k.reqs))]
				if _, err := c.Write(req); err != nil {
					fail(err.Error())
					break
				}
				resp, err := http.ReadResponse(br, nil)
				if err == nil {
					_, err = io.Copy(io.Discard, resp.Body)
					resp.Body.Close()
				}
				if err != nil {
					fail(err.Error())
					break
				}
				if resp.StatusCode != k.status {
					fail(fmt.Sprintf("%s: status %d", k.name, resp.StatusCode))
					break
				}
				if t.After(measureFrom) {
					mine[k.name] = append(mine[k.name], time.Since(t))
				}
			}
			mu.Lock()
			for k, v := range mine {
				lat[k] = append(lat[k], v...)
			}
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	secs := time.Since(measureFrom).Seconds()
	if secs > dur.Seconds()+1 {
		secs = dur.Seconds()
	}
	out := map[string]any{"errors": errs, "first_error": firstErr, "conns": *conns, "mix": *mix}
	var all []time.Duration
	per := map[string]stats{}
	for k, v := range lat {
		all = append(all, v...)
		per[k] = summarize(v, secs)
	}
	out["total"] = summarize(all, secs)
	out["kinds"] = per
	if *pid != 0 {
		t1, rss, hwm := procStat(*pid)
		const hz = 100 // USER_HZ on Linux
		cpu := float64(t1-t0) / hz
		out["server_cpu_s"] = cpu
		out["server_cores_busy"] = cpu / secs
		if len(all) > 0 {
			out["server_cpu_us_per_req"] = cpu * 1e6 / float64(len(all))
		}
		out["server_rss_kib"] = rss
		out["server_peak_rss_kib"] = hwm
	}
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) == nil {
		cpu := float64(ru.Utime.Nano()+ru.Stime.Nano()) / 1e9
		out["load_cores_busy"] = cpu / time.Since(start).Seconds()
	}
	json.NewEncoder(os.Stdout).Encode(out)
}
