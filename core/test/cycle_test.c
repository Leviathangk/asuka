// Cycles through an env (rt/cycle.c): let go of once its owner is and
// nothing else holds them, and never before.
#include "t.h"
#include "rt/rt.h"
#include "rt/sched.h"
#include "rt/cycle.h"
#include "signal/signal.h"

static const uint8_t refs2[2] = {AK_K_REF, AK_K_REF};
static const ak_shape env_shape = {.name = "Env", .nfields = 2, .kinds = refs2};

static ak_val nothing(ak_closure *c, ak_val *args, uint32_t n) {
	AK_UNUSED(c), AK_UNUSED(args), AK_UNUSED(n);
	return (ak_val){0};
}

// A component's: its env in a box, and a var's box the env holds, holding
// a closure over the env.
typedef struct {
	ak_closure *f;
	ak_struct *env;
	void *also;  // the env's second field
} comp;

static void make(void *ctx) {
	comp *c = ctx;
	ak_box *box = ak_box_new(AK_K_REF, (ak_val){0});
	ak_env_made(box);
	ak_box *var = ak_box_new(AK_K_REF, (ak_val){0});
	ak_struct *env = ak_struct_new(&env_shape);
	env->f[0].p = var;
	env->f[1].p = ak_retain(c->also);
	ak_closure *f = ak_closure_new(nothing, NULL, 1, refs2);
	f->caps[0].p = ak_retain(env);
	var->v.p = f;
	box->v.p = env;
	ak_env_whole(env);
	c->f = f, c->env = env;
	ak_release(box);
}

static ak_owner *made(comp *c) {
	ak_owner *o = ak_root_new();
	ak_with_owner(o, make, c);
	return o;
}

TEST(a_cycle_goes_with_its_owner) {
	int64_t live = ak_obj_live;
	comp c = {0};
	ak_owner *o = made(&c);
	ak_sched_run_posted();
	ak_cycles_run(true);
	CHECK_EQ_INT(ak_obj_live, live + 4);  // its owner is there
	ak_owner_dispose(o);
	CHECK_EQ_INT(ak_obj_live, live + 3);  // its box went; the rest not in the middle of the turn
	ak_sched_run_posted();
	CHECK_EQ_INT(ak_obj_live, live);
}

TEST(a_closure_held_outside_keeps_it) {
	int64_t live = ak_obj_live;
	comp c = {0};
	ak_owner *o = made(&c);
	ak_closure *f = ak_retain(c.f);
	ak_owner_dispose(o);
	ak_sched_run_posted();
	for (int i = 0; i < 10; i++) ak_cycles_run(true);
	CHECK_EQ_INT(ak_obj_live, live + 3);
	CHECK(f->caps[0].p == c.env && ((ak_box *)c.env->f[0].p)->v.p == f);
	ak_release(f);
	ak_cycles_run(true);
	CHECK_EQ_INT(ak_obj_live, live);
}

// One env held outside holds another that isn't.
TEST(what_a_live_one_holds_is_live) {
	int64_t live = ak_obj_live;
	comp a = {0};
	ak_owner *oa = made(&a);
	comp b = {.also = a.env};
	ak_owner *ob = made(&b);
	ak_closure *f = ak_retain(b.f);
	ak_owner_dispose(oa);
	ak_owner_dispose(ob);
	ak_sched_run_posted();
	CHECK_EQ_INT(ak_obj_live, live + 6);
	CHECK(((ak_box *)a.env->f[0].p)->v.p == a.f);
	ak_release(f);
	ak_cycles_run(true);
	CHECK_EQ_INT(ak_obj_live, live);
}

// An env whose owner is there isn't looked into, and what it holds stays.
TEST(an_owned_env_is_live) {
	int64_t live = ak_obj_live;
	comp a = {0};
	ak_owner *oa = made(&a);
	comp b = {.also = a.env};
	ak_owner *ob = made(&b);
	ak_owner_dispose(ob);
	ak_sched_run_posted();
	CHECK_EQ_INT(ak_obj_live, live + 4);
	CHECK(((ak_box *)a.env->f[0].p)->v.p == a.f);
	ak_owner_dispose(oa);
	ak_sched_run_posted();
	CHECK_EQ_INT(ak_obj_live, live);
}

// One found live is asked about less often, and goes in the end as
// others do.
TEST(asked_again_as_others_go) {
	int64_t live = ak_obj_live;
	comp c = {0};
	ak_owner *o = made(&c);
	ak_closure *f = ak_retain(c.f);
	ak_owner_dispose(o);
	for (int i = 0; i < 100; i++) {
		if (i == 50) ak_release(f);
		comp d = {0};
		ak_owner *od = made(&d);
		ak_owner_dispose(od);
		ak_sched_run_posted();
		if (i < 50) CHECK_EQ_INT(ak_obj_live, live + 3);
	}
	CHECK_EQ_INT(ak_obj_live, live);
}

TEST(many_at_once) {
	int64_t live = ak_obj_live;
	static ak_owner *os[2000];
	comp prev = {0};
	for (int i = 0; i < 2000; i++) {
		comp c = {.also = prev.env};
		os[i] = made(&c);
		prev = c;
	}
	for (int i = 0; i < 2000; i++) ak_owner_dispose(os[i]);
	ak_sched_run_posted();
	CHECK_EQ_INT(ak_obj_live, live);
}

TEST(released_with_its_cycles) {
	int64_t live = ak_obj_live;
	comp c = {0};
	make(&c);  // no owner: a worker's
	ak_cycle_release(ak_retain(c.env));
	CHECK_EQ_INT(ak_obj_live, live);
	make(&c);
	ak_closure *f = ak_retain(c.f);
	ak_cycle_release(ak_retain(c.env));
	CHECK_EQ_INT(ak_obj_live, live + 3);
	ak_cycle_release(f);
	CHECK_EQ_INT(ak_obj_live, live);
}

T_MAIN()
