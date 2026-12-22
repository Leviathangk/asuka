// cycle.c: the cycles a component's or a store's env is in, broken as it
// goes.
//
// Values can't make cycles, but an env can: a state may be given a
// closure over the component (onDone = () => close()), so the env holds
// the state, the state the closure and the closure the env. Whatever a
// memo, a follow, an effect or a load holds goes with its owner; a
// state's value doesn't, since a closure that outlives the component (a
// callback the platform still has) may read it.
//
// So an env whose owner went and that's held still (env_gone) is queued,
// and once the turn's work is done (ak_ready) ak_cycles_run asks what
// holds it: it goes through what the queued envs hold, counting the
// references among those objects. One with more references than that is
// held from outside, and it and all it reaches are live. The rest hold
// only each other: the boxes and the states among them, which every
// cycle goes through (only they change after they're made), are emptied,
// and counting frees them. Nothing is freed that anything outside holds,
// a frame's register, a view or an object this doesn't know the
// references of included; a pointer borrowed from one of those is as
// safe as it was.
//
// An env that's live is looked at again later: after the turn (a task
// cancelled with it has unwound), then as other envs go, less often each
// time.
//
// It costs nothing while envs live, and little as most go: only those
// the compiler says may hold themselves are asked about, and only one
// still held is looked into, but not into envs whose owner is there
// (AK_ENV_LIVE), such as the stores it uses.
#include "rt/cycle.h"
#include "rt/sched.h"
#include "signal/signal.h"

#define AK_ENV_LIVE 1  // a struct's h.flags

void (*ak_cycle_refs)(const ak_obj *o, ak_cycle_each each, void *ctx);
void (*ak_cycle_clear)(ak_obj *o);
bool (*ak_cycle_own)(const ak_obj *o);

// A queued object: an env, or a state one held that a closure outside
// still holds. The queue holds a reference.
typedef struct {
	ak_obj *o;
	uint8_t tries;   // the runs that found it live
	uint8_t wait;    // the runs to leave it out of
} cand;

typedef struct {
	AK_VEC(cand) q;
	bool queued;  // a run is
} cycles;

static cycles main_cycles;

static void cycles_free(void *p) {
	cycles *c = p;
	for (uint32_t i = 0; i < c->q.len; i++) ak_release(c->q.data[i].o);
	ak_vec_free(&c->q);
	if (c != &main_cycles) ak_free(c);
}

static cycles *cycles_of(void) {
	ak_loop *l = ak_loop_current();
	if (ak_loop_is_main(l)) return &main_cycles;
	cycles *c = ak_loop_slot(l, AK_LOOP_CYCLES);
	if (!c) {
		c = ak_alloc(sizeof *c);
		memset(c, 0, sizeof *c);
		ak_loop_set_slot(l, AK_LOOP_CYCLES, c, cycles_free);
	}
	return c;
}

// ---- What holds what ----

typedef struct {
	ak_obj *o;
	uint32_t in;  // the references to it counted: the queue's, and those of the objects gone through
	bool seen;    // reached (a queued object left out of the run, once something reaches it)
	bool live;
} node;

typedef struct {
	AK_VEC(node) nodes;
	AK_VEC(uint32_t) todo;
	uint32_t *slots;  // a hash table of nodes' indexes + 1, by address
	uint32_t cap;     // a power of two
	bool marking;     // the second pass: what the live reach
} graph;

static uint32_t slot_of(const graph *g, const ak_obj *o) {
	uint32_t h = (uint32_t)(((uint64_t)(uintptr_t)o >> 3) * UINT64_C(0x9E3779B97F4A7C15) >> 32);
	for (uint32_t i = h & (g->cap - 1);; i = (i + 1) & (g->cap - 1))
		if (!g->slots[i] || g->nodes.data[g->slots[i] - 1].o == o) return i;
}

static uint32_t node_of(graph *g, ak_obj *o) {
	if (g->nodes.len * 2 >= g->cap) {
		ak_free(g->slots);
		g->cap = g->cap ? g->cap * 2 : 64;
		g->slots = ak_alloc(sizeof(uint32_t) * g->cap);
		memset(g->slots, 0, sizeof(uint32_t) * g->cap);
		for (uint32_t i = 0; i < g->nodes.len; i++) g->slots[slot_of(g, g->nodes.data[i].o)] = i + 1;
	}
	uint32_t s = slot_of(g, o);
	if (!g->slots[s]) {
		ak_vec_push(&g->nodes, ((node){.o = o}));
		g->slots[s] = g->nodes.len;
	}
	return g->slots[s] - 1;
}

// node_at is o's node, made when it has none: valid until the next made.
static node *node_at(graph *g, ak_obj *o) {
	uint32_t i = node_of(g, o);
	return &g->nodes.data[i];
}

static void reach(void *ctx, void *ref) {
	graph *g = ctx;
	ak_obj *o = ref;
	if (!o || o->rc == AK_RC_IMMORTAL || o->tag == AK_TAG_STR || o->tag == AK_TAG_BYTES) return;
	if (o->tag == AK_TAG_STRUCT && (o->flags & AK_ENV_LIVE)) return;
	uint32_t i = node_of(g, o);
	node *n = &g->nodes.data[i];
	if (g->marking) {
		if (n->live) return;
		n->live = true;
	} else {
		n->in++;
		if (n->seen) return;
		n->seen = true;
	}
	ak_vec_push(&g->todo, i);
}

static void go_through(graph *g) {
	while (g->todo.len) {
		ak_obj *o = g->nodes.data[ak_vec_pop(&g->todo)].o;
		if (!ak_obj_each_ref(o, reach, g) && ak_cycle_refs) ak_cycle_refs(o, reach, g);
	}
}

// find counts the references among what the seen nodes reach, and marks
// the live: how many aren't.
static uint32_t find(graph *g) {
	for (uint32_t i = 0; i < g->nodes.len; i++)
		if (g->nodes.data[i].seen) ak_vec_push(&g->todo, i);
	go_through(g);
	g->marking = true;
	uint32_t dead = 0;
	for (uint32_t i = 0; i < g->nodes.len; i++) {
		node *n = &g->nodes.data[i];
		if (!n->seen || n->live) continue;
		AK_ASSERT(n->o->rc >= n->in);
		if (n->o->rc == n->in) continue;
		n->live = true;
		ak_vec_push(&g->todo, i);
		go_through(g);
	}
	for (uint32_t i = 0; i < g->nodes.len; i++) dead += g->nodes.data[i].seen && !g->nodes.data[i].live;
	return dead;
}

// break_dead lets go of the nodes that aren't live: held while the
// states and boxes among them are emptied, then released.
static void break_dead(graph *g) {
	uint32_t n = 0;
	for (uint32_t i = 0; i < g->nodes.len; i++) {
		node *d = &g->nodes.data[i];
		if (d->seen && !d->live) g->nodes.data[n++] = (node){.o = ak_retain(d->o)};
	}
	for (uint32_t i = 0; i < n; i++) {
		ak_obj *o = g->nodes.data[i].o;
		if (o->tag == AK_TAG_BOX && o->aux == AK_K_REF) {
			void *p = ((ak_box *)o)->v.p;
			((ak_box *)o)->v.p = NULL;
			ak_release(p);
		} else if (o->tag == AK_TAG_CELL && ak_cycle_clear) {
			ak_cycle_clear(o);
		}
	}
	for (uint32_t i = 0; i < n; i++) ak_release(g->nodes.data[i].o);
}

static void graph_free(graph *g) {
	ak_vec_free(&g->nodes);
	ak_vec_free(&g->todo);
	ak_free(g->slots);
}

// ---- The queue ----

static void run_ready(void *ctx) {
	AK_UNUSED(ctx);
	cycles *c = cycles_of();
	if (!c->queued) return;
	ak_cycles_run(false);
}

// own_state is the i'th member of the env o when it's a state of its own
// (ak_cycle_own), or NULL.
static ak_obj *own_state(const ak_obj *o, uint16_t i) {
	const ak_struct *e = (const ak_struct *)o;
	ak_obj *f = e->shape->kinds[i] == AK_K_REF ? e->f[i].p : NULL;
	return f && ak_cycle_own && ak_cycle_own(f) ? f : NULL;
}

static uint16_t members(const ak_obj *o) { return o->tag == AK_TAG_STRUCT ? ((const ak_struct *)o)->shape->nfields : 0; }

// alone reports whether o, queued, is held by the queue only, and an
// env's states by the env only. (A state in one of the snapshots of the
// env its members' closures have, lang/ir's holding, may be in a cycle
// without it.)
static bool alone(const ak_obj *o) {
	if (o->rc != 1) return false;
	for (uint16_t i = 0; i < members(o); i++) {
		const ak_obj *f = own_state(o, i);
		if (f && f->rc != 1) return false;
	}
	return true;
}

static void env_gone(void *ctx) {
	// The env, not its box, which only the closures made before it was
	// whole have.
	ak_obj *env = ak_retain(((ak_box *)ctx)->v.p);
	ak_release(ctx);
	if (!env) return;  // it threw as it was made
	env->flags &= (uint8_t)~AK_ENV_LIVE;
	if (alone(env)) {
		ak_release(env);
		return;
	}
	cycles *c = cycles_of();
	ak_vec_push(&c->q, ((cand){.o = env}));
	if (c->queued) return;
	c->queued = true;
	ak_ready(run_ready, NULL);
}

void ak_env_made(ak_box *box) {
	if (ak_current_owner()) ak_on_cleanup(env_gone, ak_retain(box));
}

void ak_env_whole(void *env) {
	ak_owner *o = ak_current_owner();
	if (o && !ak_owner_disposed(o)) ((ak_obj *)env)->flags |= AK_ENV_LIVE;
}

// settle_dead lets go of the queued objects of q that g found dead, and
// queues the states of theirs that a closure outside still holds; the
// others go back in the queue. True when some should be looked at again
// after the turn.
static bool settle_dead(cycles *c, graph *g, const cand *q, uint32_t n) {
	bool again = false;
	for (uint32_t i = 0; i < n; i++) {
		cand d = q[i];
		const node *x = node_at(g, d.o);
		if (!x->seen) {
			ak_vec_push(&c->q, d);
			continue;
		}
		if (x->live) {
			if (d.tries < 6) d.tries++;
			d.wait = (uint8_t)((1u << (d.tries - 1)) - 1);
			again |= d.tries == 1;
			ak_vec_push(&c->q, d);
			continue;
		}
		for (uint16_t j = 0; j < members(d.o); j++) {
			ak_obj *f = own_state(d.o, j);
			if (!f || !node_at(g, f)->live) continue;
			ak_vec_push(&c->q, ((cand){.o = ak_retain(f)}));
			again = true;
		}
		ak_vec_push(&g->todo, i);  // released once the cycles are broken
	}
	return again;
}

void ak_cycles_run(bool all) {
	cycles *c = cycles_of();
	c->queued = false;
	if (!c->q.len) return;
	// What's released may queue more: the queue is taken whole.
	AK_VEC(cand) q = {c->q.data, c->q.len, c->q.cap};
	c->q.data = NULL;
	c->q.len = c->q.cap = 0;
	// Those held by nothing else now go as they are.
	uint32_t n = 0;
	for (uint32_t i = 0; i < q.len; i++) {
		if (alone(q.data[i].o)) ak_release(q.data[i].o);
		else q.data[n++] = q.data[i];
	}
	graph g = {0};
	for (uint32_t i = 0; i < n; i++) {
		node *x = node_at(&g, q.data[i].o);
		x->in++;
		if (all || !q.data[i].wait) x->seen = true;
		else q.data[i].wait--;
	}
	uint32_t dead = find(&g);
	bool again = settle_dead(c, &g, q.data, n);
	uint32_t ngone = g.todo.len;
	if (dead) break_dead(&g);
	for (uint32_t i = 0; i < ngone; i++) ak_release(q.data[g.todo.data[i]].o);
	graph_free(&g);
	ak_vec_free(&q);
	if (again && !c->queued) {
		c->queued = true;
		ak_post(run_ready, NULL);
	}
}

void ak_cycles_end(void) {
	ak_cycles_run(true);
	ak_loop *l = ak_loop_current();
	cycles *c = cycles_of();
	if (c != &main_cycles) ak_loop_set_slot(l, AK_LOOP_CYCLES, NULL, NULL);
	c->queued = false;
	cycles_free(c);
}

void ak_cycle_release(void *p) {
	ak_obj *o = p;
	if (o && o->rc != 1 && o->rc != AK_RC_IMMORTAL) {
		graph g = {0};
		node *x = node_at(&g, o);
		x->in = 1;  // the caller's
		x->seen = true;
		if (find(&g)) break_dead(&g);
		graph_free(&g);
	}
	ak_release(p);
}
