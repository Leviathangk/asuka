// The users API (../README.md) on Bun: Bun.serve's routes, JSON.stringify
// and JSON.parse, and the HTML escaped with Bun.escapeHTML (Bun has no
// templates). What ../go, ../zig, ../roc and ../asuka serve too.
// `PORT=8080 ./server` (bun build --compile), or `bun main.ts`.

type User = { id: number; name: string; email: string; age: number; active: boolean; bio: string };

const users: User[] = [];
for (let i = 1; i <= 1000; i++) {
  users.push({
    id: i,
    name: `User ${i}`,
    email: `user${i}@example.com`,
    age: 18 + ((i * 7) % 60),
    active: i % 3 !== 0,
    bio: `Likes <b>tea</b> & "code" #${i}`,
  });
}

const json = (status: number, value: unknown) =>
  new Response(JSON.stringify(value), { status, headers: { "content-type": "application/json" } });
const notFound = () => json(404, { error: "not found" });
const invalid = () => json(400, { error: "invalid user" });

function findUser(id: string): User | undefined {
  if (!/^[+-]?\d+$/.test(id)) return undefined;
  const n = Number(id);
  return n >= 1 && n <= users.length ? users[n - 1] : undefined;
}

function queryInt(q: URLSearchParams, name: string, def: number): number {
  const v = q.get(name);
  return v !== null && /^[+-]?\d+$/.test(v) ? Number(v) : def;
}

const esc = Bun.escapeHTML;

function page(u: User): string {
  let html = `<!DOCTYPE html><html><head><title>${esc(u.name)}</title></head><body><h1>${esc(u.name)}</h1><p>${esc(u.bio)}</p><p>${esc(u.email)}</p><ul>`;
  for (let k = 0; k < 10; k++) {
    const o = users[(u.id + k) % 1000];
    html += `<li><a href="/users/${o.id}">${esc(o.name)}</a> (${o.age})</li>`;
  }
  return html + "</ul></body></html>";
}

const port = Number(process.env.PORT || 8080);
Bun.serve({
  hostname: "127.0.0.1",
  port,
  routes: {
    "/health": {
      GET: () => new Response("ok", { headers: { "content-type": "text/plain; charset=utf-8" } }),
    },
    "/api/users": {
      GET: (req) => {
        const q = new URL(req.url).searchParams;
        const minAge = queryInt(q, "min_age", 0);
        const offset = Math.max(queryInt(q, "offset", 0), 0);
        const limit = Math.min(Math.max(queryInt(q, "limit", 20), 0), 100);
        const matching = users.filter((u) => u.age >= minAge);
        return json(200, { total: matching.length, users: matching.slice(offset, offset + limit) });
      },
      POST: async (req) => {
        const body = await req.text();
        if (body.length > 64 * 1024) return invalid();
        let u: any;
        try {
          u = JSON.parse(body);
        } catch {
          return invalid();
        }
        if (typeof u !== "object" || u === null || Array.isArray(u)) return invalid();
        const { name = "", email = "", age = 0 } = u;
        if (typeof name !== "string" || typeof email !== "string" || !Number.isInteger(age)) return invalid();
        if (name === "" || !email.includes("@") || age < 0 || age > 150) return invalid();
        return json(201, { id: 1001, name, email, age, active: true, bio: "" });
      },
    },
    "/api/users/:id": {
      GET: (req) => {
        const u = findUser(req.params.id);
        return u ? json(200, u) : notFound();
      },
    },
    "/users/:id": {
      GET: (req) => {
        const u = findUser(req.params.id);
        if (!u) return notFound();
        return new Response(page(u), { headers: { "content-type": "text/html; charset=utf-8" } });
      },
    },
  },
  fetch: () => notFound(),
});
console.log(`listening on 127.0.0.1:${port}`);
