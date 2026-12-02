// Command server is the users API (../README.md) on Go's standard
// library: net/http's ServeMux, encoding/json, html/template. What
// ../roc and ../asuka serve too. `PORT=8080 ./server`.
package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"strconv"
	"strings"
)

type User struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Age    int64  `json:"age"`
	Active bool   `json:"active"`
	Bio    string `json:"bio"`
}

type NewUser struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Age   int64  `json:"age"`
}

type Page struct {
	Total int    `json:"total"`
	Users []User `json:"users"`
}

var users = makeUsers(1000)

func makeUsers(n int64) []User {
	us := make([]User, 0, n)
	for i := int64(1); i <= n; i++ {
		us = append(us, User{
			ID:     i,
			Name:   fmt.Sprintf("User %d", i),
			Email:  fmt.Sprintf("user%d@example.com", i),
			Age:    18 + (i*7)%60,
			Active: i%3 != 0,
			Bio:    fmt.Sprintf("Likes <b>tea</b> & \"code\" #%d", i),
		})
	}
	return us
}

var page = template.Must(template.New("user").Parse(`<!DOCTYPE html><html><head><title>{{.User.Name}}</title></head><body><h1>{{.User.Name}}</h1><p>{{.User.Bio}}</p><p>{{.User.Email}}</p><ul>{{range .Related}}<li><a href="/users/{{.ID}}">{{.Name}}</a> ({{.Age}})</li>{{end}}</ul></body></html>`))

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func notFound(w http.ResponseWriter) {
	writeJSON(w, 404, map[string]string{"error": "not found"})
}

func findUser(id string) (User, bool) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n < 1 || n > int64(len(users)) {
		return User{}, false
	}
	return users[n-1], true
}

func queryInt(r *http.Request, name string, def int) int {
	if n, err := strconv.Atoi(r.URL.Query().Get(name)); err == nil {
		return n
	}
	return def
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /api/users", func(w http.ResponseWriter, r *http.Request) {
		minAge := int64(queryInt(r, "min_age", 0))
		offset := max(queryInt(r, "offset", 0), 0)
		limit := min(max(queryInt(r, "limit", 20), 0), 100)
		var matching []User
		for _, u := range users {
			if u.Age >= minAge {
				matching = append(matching, u)
			}
		}
		start := min(offset, len(matching))
		end := min(start+limit, len(matching))
		writeJSON(w, 200, Page{Total: len(matching), Users: matching[start:end]})
	})
	mux.HandleFunc("POST /api/users", func(w http.ResponseWriter, r *http.Request) {
		var u NewUser
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&u)
		if err != nil || u.Name == "" || !strings.Contains(u.Email, "@") || u.Age < 0 || u.Age > 150 {
			writeJSON(w, 400, map[string]string{"error": "invalid user"})
			return
		}
		writeJSON(w, 201, User{ID: 1001, Name: u.Name, Email: u.Email, Age: u.Age, Active: true})
	})
	mux.HandleFunc("GET /api/users/{id}", func(w http.ResponseWriter, r *http.Request) {
		u, ok := findUser(r.PathValue("id"))
		if !ok {
			notFound(w)
			return
		}
		writeJSON(w, 200, u)
	})
	mux.HandleFunc("GET /users/{id}", func(w http.ResponseWriter, r *http.Request) {
		u, ok := findUser(r.PathValue("id"))
		if !ok {
			notFound(w)
			return
		}
		related := make([]User, 0, 10)
		for k := int64(0); k < 10; k++ {
			related = append(related, users[(u.ID+k)%1000])
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		page.Execute(w, struct {
			User    User
			Related []User
		}{u, related})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { notFound(w) })

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	fmt.Println("listening on 127.0.0.1:" + port)
	panic(http.ListenAndServe("127.0.0.1:"+port, mux))
}
