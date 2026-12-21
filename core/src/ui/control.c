// control.c: control flow in views: Show, For (keyed,
// with moved rows), Switch, Dynamic; and what a component's body uses:
// contexts (provide and use) and tasks.
//
// Each is a fragment whose render effect builds what shows. A branch or
// a row is built under an owner of its own, a root that sees the
// contexts and catchers around it, disposed when it goes: its effects
// stop, and its views are destroyed with it.
#include "ui/ui_int.h"

#include <stdio.h>
#include <string.h>

static void raise_in_run(void) {
	void *err = ak_error_take();
	if (ak_is_cancel(err)) ak_release(err);
	else ak_raise(err);  // delivered once the run returns
}

// root_under makes an owner like ak_root_new's under parent: a branch's
// or a row's, made while the effect that shows it runs but held by what
// made the effect (an owner holds its parent: made under the effect's
// own, it would keep the effect from ever being dropped).
static void new_root(void *ctx) { *(ak_owner **)ctx = ak_root_new(); }

ak_owner *ak_root_under(ak_owner *parent) {
	ak_owner *o = NULL;
	if (parent && !ak_owner_disposed(parent)) ak_with_owner(parent, new_root, &o);
	else o = ak_root_new();
	return o;
}

static ak_owner *creator(void) {
	ak_owner *o = ak_current_owner();
	if (o) ak_owner_retain(o);
	return o;
}

// ---- Branches: Show and Switch ----

typedef struct {
	ak_view *f;  // the fragment, retained
	ak_closure *sel, *a, *b;  // Show: cond, then, otherwise; Switch: selector, build
	bool is_switch;
	bool has;      // a branch was chosen
	int64_t state;
	ak_view *shown;  // f's kid (f holds it)
	ak_owner *branch;
	ak_owner *owner;  // what made it, retained
	ak_path *path;
	ak_comp_info info;
} branch_t;

typedef struct {
	branch_t *s;
	ak_closure *build;
	ak_val arg;
	uint32_t nargs;
} branch_build;

static void build_branch(void *ctx) {
	branch_build *bb = ctx;
	branch_t *s = bb->s;
	ak_view *v = ak_ui_build(s->f->r, bb->build, &bb->arg, bb->nargs);
	if (v) {
		s->shown = v;
		ak_view_append(s->f, v);
		ak_release(v);
	}
}

static void clear_branch(branch_t *s) {
	if (s->shown) {
		ak_view_remove(s->f, s->shown, true);
		s->shown = NULL;
	}
	if (s->branch) {
		ak_owner *o = s->branch;
		s->branch = NULL;
		ak_owner_dispose(o);
	}
}

static void branch_run(void *ctx) {
	branch_t *s = ctx;
	ak_val v = ak_call(s->sel, NULL, 0);
	if (ak_error_pending()) {
		raise_in_run();
		return;
	}
	int64_t state = s->is_switch ? v.i : (v.i != 0);
	if (s->has && state == s->state) return;
	s->has = true;
	s->state = state;
	clear_branch(s);
	ak_closure *build = s->is_switch ? s->a : state ? s->a : s->b;
	if (!build) return;
	char seg[32];
	int n = s->is_switch ? snprintf(seg, sizeof seg, "?%lld", (long long)state) : snprintf(seg, sizeof seg, "%s", state ? "?then" : "?else");
	ak_path_frame pf;
	ak_path_push_stack(&pf, s->path, seg, (size_t)n);
	s->branch = ak_root_under(s->owner);
	branch_build bb = {s, build, {.i = state}, s->is_switch ? 1 : 0};
	ak_with_owner(s->branch, build_branch, &bb);
	ak_path_pop_stack(&pf);
}

static void branch_drop(void *ctx) {
	branch_t *s = ctx;
	clear_branch(s);
	ak_release(s->f);
	ak_release(s->sel);
	ak_release(s->a);
	ak_release(s->b);
	ak_path_release(s->path);
	if (s->owner) ak_owner_release(s->owner);
	ak_free(s);
}

// branch_describe names an if or a match in a view as its source says
// it: "Card's if at card.asuka:12".
static void branch_describe(void *ctx, char *buf, size_t n) {
	branch_t *s = ctx;
	ak_vm_where(s->sel, s->is_switch ? "match" : "if", buf, n);
}

static const void *branch_site(void *ctx) { return ak_vm_where_site(((branch_t *)ctx)->sel); }

static ak_view *branch_new(ak_closure *sel, ak_closure *a, ak_closure *b, bool is_switch, const char *label) {
	ak_view *f = ak_frag_new();
	branch_t *s = ak_alloc(sizeof *s);
	s->f = ak_retain(f);
	s->sel = ak_retain(sel);
	s->a = ak_retain(a);
	s->b = ak_retain(b);
	s->is_switch = is_switch;
	s->owner = creator();
	s->path = ak_path_capture();
	s->info = (ak_comp_info){.drop = branch_drop, .label = label, .describe = branch_describe, .site = branch_site};
	ak_effect_new(branch_run, s, AK_EFFECT_RENDER, &s->info);
	return f;
}

ak_view *ak_ui_show(ak_closure *cond, ak_closure *then, ak_closure *otherwise) { return branch_new(cond, then, otherwise, false, "Show"); }

ak_view *ak_ui_switch(ak_closure *selector, ak_closure *build) { return branch_new(selector, build, NULL, true, "Switch"); }

// ---- Dynamic ----

typedef struct {
	ak_view *f;
	ak_closure *build;
	ak_view *shown;
	ak_owner *owner;  // what made it, retained
	ak_owner *built;  // what the last build made
	ak_path *path;
	ak_comp_info info;
	ak_val out;
} dyn_t;

static void dyn_build(void *ctx) {
	dyn_t *d = ctx;
	ak_ui_root *pr = ak_ui.cur;
	ak_ui.cur = d->f->r;
	d->out = ak_call(d->build, NULL, 0);
	ak_ui.cur = pr;
}

static void dyn_clear(dyn_t *d) {
	if (d->shown) {
		ak_view_remove(d->f, d->shown, true);
		d->shown = NULL;
	}
	if (d->built) {
		ak_owner *o = d->built;
		d->built = NULL;
		ak_owner_dispose(o);
	}
}

// dyn_run builds again, tracked: everything build reads (and what the
// components it calls read) makes it build again. What a build makes is
// under an owner of its own, disposed as it builds again.
static void dyn_run(void *ctx) {
	dyn_t *d = ctx;
	dyn_clear(d);
	ak_path_frame pf;
	ak_path_push_stack(&pf, d->path, "~", 1);
	d->built = ak_root_under(d->owner);
	d->out = (ak_val){0};
	ak_with_owner_tracked(d->built, dyn_build, d);
	ak_path_pop_stack(&pf);
	if (ak_error_pending()) {
		raise_in_run();
		return;
	}
	ak_view *v = d->out.p;
	if (v) {
		ak_view_finalize(v);
		d->shown = v;
		ak_view_append(d->f, v);
		ak_release(v);
	}
}

static void dyn_drop(void *ctx) {
	dyn_t *d = ctx;
	dyn_clear(d);
	ak_release(d->f);
	ak_release(d->build);
	ak_path_release(d->path);
	if (d->owner) ak_owner_release(d->owner);
	ak_free(d);
}

ak_view *ak_ui_dynamic(ak_closure *build) {
	ak_view *f = ak_frag_new();
	dyn_t *d = ak_alloc(sizeof *d);
	d->f = ak_retain(f);
	d->build = ak_retain(build);
	d->owner = creator();
	d->path = ak_path_capture();
	d->info = (ak_comp_info){.drop = dyn_drop, .label = "Dynamic"};
	ak_effect_new(dyn_run, d, AK_EFFECT_RENDER, &d->info);
	return f;
}

// ---- For ----

typedef struct {
	ak_view *f;
	ak_closure *items, *key, *row;
	ak_kind key_kind;
	AK_VEC(ak_row) rows, next;
	uint32_t *table;  // old rows by key: index + 1, 0 empty
	uint32_t table_cap;
	AK_VEC(uint8_t) taken;
	AK_VEC(int64_t) tails, prev;
	AK_VEC(uint8_t) stay;
	AK_VEC(ak_val) keys;  // the new items' keys
	AK_VEC(ak_view *) gone;  // the removed rows' views (scratch)
	ak_owner *owner;      // what made it, retained: its rows' owners' parent
	ak_path *path;
	ak_comp_info info;
	bool over_path;       // its items are a path's (src), not items()'s
	ak_fsrc src;
	uint16_t *key_fields; // direct field-path key for non-path For (no closure call per item)
	uint16_t key_nf;
} for_t;

static void key_seg(ak_buf *b, ak_val k, ak_kind kind) {
	ak_buf_u8(b, '[');
	if (kind == AK_K_INT || kind == AK_K_BOOL) ak_buf_printf(b, "%lld", (long long)k.i);
	else if (kind == AK_K_FLOAT) ak_buf_printf(b, "%g", k.f);
	else if (k.p && ((ak_obj *)k.p)->tag == AK_TAG_STR) ak_buf_put(b, ((ak_str *)k.p)->data, ((ak_str *)k.p)->len);
	else ak_buf_printf(b, "#%016llx", (unsigned long long)ak_val_hash(k, kind));
	ak_buf_u8(b, ']');
}

static const char *key_seg_buf(char *sbuf, size_t cap, ak_buf *heap, ak_val k, ak_kind kind, size_t *out_len) {
	int n = -1;
	if (kind == AK_K_INT || kind == AK_K_BOOL) n = snprintf(sbuf, cap, "[%lld]", (long long)k.i);
	else if (kind == AK_K_FLOAT) n = snprintf(sbuf, cap, "[%g]", k.f);
	else if (k.p && ((ak_obj *)k.p)->tag == AK_TAG_STR) {
		ak_str *s = k.p;
		if (s->len + 2 <= cap) {
			sbuf[0] = '[';
			memcpy(sbuf + 1, s->data, s->len);
			sbuf[s->len + 1] = ']';
			*out_len = s->len + 2;
			return sbuf;
		}
	} else {
		n = snprintf(sbuf, cap, "[#%016llx]", (unsigned long long)ak_val_hash(k, kind));
	}
	if (n >= 0 && (size_t)n < cap) {
		*out_len = (size_t)n;
		return sbuf;
	}
	key_seg(heap, k, kind);
	*out_len = heap->len;
	return (const char *)heap->data;
}

typedef struct {
	ak_ui_root *r;
	ak_closure *row;
	ak_val args[2];
	ak_view *out;
} row_build;

static void build_row(void *ctx) {
	row_build *rb = ctx;
	rb->out = ak_ui_build(rb->r, rb->row, rb->args, 2);
}

// ak_row_make makes a row of item at index i: its cells, its owner, its
// view (owned by the row; NULL if it built nothing).
void ak_row_make(ak_row *rw, ak_ui_root *r, ak_closure *row, ak_path *path, ak_owner *parent, ak_val item, ak_kind item_kind, int64_t i, ak_kind key_kind) {
	ak_retain_val(item, item_kind);
	rw->cell_item = ak_vm_cell_new(item, item_kind, NULL).p;
	rw->cell_index = ak_vm_cell_new((ak_val){.i = i}, AK_K_INT, NULL).p;
	rw->owner = ak_root_under(parent);
	char sbuf[64];
	ak_buf heap = {0};
	size_t seglen = 0;
	const char *seg = key_seg_buf(sbuf, sizeof sbuf, &heap, rw->key, key_kind, &seglen);
	ak_path_frame pf;
	ak_path_push_stack(&pf, path, seg, seglen);
	row_build rb = {r, row, {ak_vm_acc_cell(rw->cell_item), ak_vm_acc_cell(rw->cell_index)}, NULL};
	ak_with_owner(rw->owner, build_row, &rb);
	ak_release(rb.args[0].p);
	ak_release(rb.args[1].p);
	ak_path_pop_stack(&pf);
	if (heap.data) ak_buf_free(&heap);
	rw->el = rb.out;
}

void ak_row_make_at(ak_row *rw, ak_ui_root *r, ak_closure *row, ak_path *path, ak_owner *parent, void *acc, ak_effect *eff, ak_val item, ak_kind item_kind, int64_t i, ak_kind key_kind) {
	rw->cell_item = NULL;
	rw->cell_index = ak_vm_cell_new((ak_val){.i = i}, AK_K_INT, NULL).p;
	rw->item_acc = ak_vm_acc_row(acc, rw->cell_index, item_kind, eff).p;
	ak_vm_acc_row_set(rw->item_acc, item, item_kind);
	rw->owner = ak_root_under(parent);
	char sbuf[64];
	ak_buf heap = {0};
	size_t seglen = 0;
	const char *seg = key_seg_buf(sbuf, sizeof sbuf, &heap, rw->key, key_kind, &seglen);
	ak_path_frame pf;
	ak_path_push_stack(&pf, path, seg, seglen);
	row_build rb = {r, row, {{.p = ak_retain(rw->item_acc)}, ak_vm_acc_cell(rw->cell_index)}, NULL};
	ak_with_owner(rw->owner, build_row, &rb);
	ak_release(rb.args[0].p);
	ak_release(rb.args[1].p);
	ak_path_pop_stack(&pf);
	if (heap.data) ak_buf_free(&heap);
	rw->el = rb.out;
}

void ak_row_move(ak_row *rw, ak_val item, ak_kind item_kind, int64_t i) {
	ak_vm_acc_row_set(rw->item_acc, item, item_kind);
	ak_vm_cell_set(rw->cell_index, (ak_val){.i = i});
}

// ---- A for over a path's items ----

void ak_fsrc_init(ak_fsrc *s, void *acc, ak_val key) {
	memset(s, 0, sizeof *s);
	s->acc = ak_retain(acc);
	ak_obj *k = key.p;
	if (k && k->tag == AK_TAG_STR) {
		// A path of the item's fields: 'f' and a field's index, each.
		ak_str *f = key.p;
		s->by_field = true;
		s->nf = (uint16_t)(f->len / 3);
		s->fields = ak_alloc(sizeof(uint16_t) * (s->nf ? s->nf : 1));
		for (uint16_t j = 0; j < s->nf; j++) s->fields[j] = (uint16_t)((uint8_t)f->data[3 * j + 1] | (uint8_t)f->data[3 * j + 2] << 8);
	} else if (k) {
		static const uint8_t at[1] = {'I'};  // what the key reads of each item: a column's
		ak_val zero = {.i = 0};
		s->key = ak_retain(key.p);
		s->cursor = ak_vm_acc_path(acc, at, 1, &zero, AK_K_REF).p;
	}
}

void ak_fsrc_free(ak_fsrc *s) {
	ak_release(s->acc);
	ak_release(s->key);
	ak_release(s->cursor);
	ak_free(s->fields);
	memset(s, 0, sizeof *s);
}

int64_t ak_fsrc_follow(ak_fsrc *s) {
	static const uint8_t len[1] = {'n'};
	ak_val n = ak_vm_acc_getp(s->acc, len, 1, NULL);
	if (ak_error_pending()) return -1;
	if (s->by_field) ak_vm_acc_keys(s->acc, s->fields, s->nf);
	if (ak_error_pending()) return -1;
	return n.i;
}

ak_arr *ak_fsrc_items(ak_fsrc *s) {
	void *t = ak_untrack_begin();
	ak_val v = ak_vm_acc_get(s->acc);
	ak_untrack_end(t);
	return v.p;
}

ak_val ak_fsrc_key(ak_fsrc *s, ak_arr *items, int64_t i, ak_kind kk) {
	if (s->by_field) {
		ak_val v = ak_arr_vals(items)[i];
		for (uint16_t j = 0; j < s->nf; j++) {
			ak_struct *st = v.p;
			if (!st) break;
			v = st->f[s->fields[j]];
		}
		ak_retain_val(v, kk);
		return v;
	}
	if (!s->key) return (ak_val){.i = i};
	ak_vm_acc_seek(s->cursor, i);
	ak_val args[2] = {{.p = s->cursor}, {.i = i}};  // (item's accessor, index)
	return ak_call(s->key, args, 2);
}

void ak_row_update(ak_row *rw, ak_val item, ak_kind item_kind, int64_t i) {
	ak_retain_val(item, item_kind);
	ak_vm_cell_set(rw->cell_item, item);
	ak_vm_cell_set(rw->cell_index, (ak_val){.i = i});
}

void ak_row_free(ak_row *rw, ak_kind key_kind) {
	// Gone first: what its owner runs as it's disposed (its cleanups, its
	// tasks' defers) reads its own item, as its for last placed it, not
	// what's at its old index now.
	if (rw->item_acc) ak_vm_acc_row_gone(rw->item_acc);
	ak_owner_dispose(rw->owner);
	rw->owner = NULL;
	ak_release(rw->cell_item);
	ak_release(rw->cell_index);
	if (rw->item_acc) {
		ak_release(rw->item_acc);
		rw->item_acc = NULL;
	}
	ak_release_val(rw->key, key_kind);
}

static ak_val key_of(for_t *s, ak_val item, int64_t i) {
	if (!s->key) return (ak_val){.i = i};
	ak_val args[2] = {item, {.i = i}};  // the key's function takes (item, index)
	return ak_call(s->key, args, 2);
}

static uint32_t find_old(for_t *s, ak_val k, uint32_t hash) {
	uint32_t cap = s->table_cap;
	for (uint32_t j = hash & (cap - 1);; j = (j + 1) & (cap - 1)) {
		uint32_t x = s->table[j];
		if (!x) return UINT32_MAX;
		ak_row *rw = &s->rows.data[x - 1];
		if (!s->taken.data[x - 1] && rw->hash == hash && ak_val_eq(rw->key, k, s->key_kind)) return x - 1;
	}
}

// lis marks the rows of next (with old >= 0) on a longest increasing
// subsequence of old positions: they stay put, the others move.
static void lis(for_t *s) {
	uint32_t n = s->next.len;
	s->stay.len = 0;
	ak_vec_reserve(&s->stay, n);
	s->stay.len = n;
	if (n) memset(s->stay.data, 0, n);  // an empty list has no data yet
	s->prev.len = 0;
	ak_vec_reserve(&s->prev, n);
	s->prev.len = n;
	s->tails.len = 0;
	for (uint32_t i = 0; i < n; i++) {
		int64_t old = s->next.data[i].old;
		if (old < 0) continue;
		uint32_t lo = 0, hi = s->tails.len;
		while (lo < hi) {
			uint32_t mid = (lo + hi) / 2;
			if (s->next.data[s->tails.data[mid]].old < old) lo = mid + 1;
			else hi = mid;
		}
		s->prev.data[i] = lo > 0 ? s->tails.data[lo - 1] : -1;
		if (lo == s->tails.len) ak_vec_push(&s->tails, (int64_t)i);
		else s->tails.data[lo] = i;
	}
	if (s->tails.len)
		for (int64_t i = s->tails.data[s->tails.len - 1]; i >= 0; i = s->prev.data[i]) s->stay.data[i] = 1;
}

// item_keys computes the items' keys into s->keys: false when one threw
// (none kept, the rows left as they are).
static bool item_keys(for_t *s, ak_arr *list) {
	uint32_t n = list ? list->len : 0;
	s->keys.len = 0;
	ak_vec_reserve(&s->keys, n);
	if (n && s->over_path && s->src.by_field && s->src.nf == 1) {
		uint16_t f0 = s->src.fields[0];
		ak_val *vals = ak_arr_vals(list);
		ak_kind kk = s->key_kind;
		for (uint32_t i = 0; i < n; i++) {
			ak_struct *item = vals[i].p;
			ak_val k = item ? item->f[f0] : (ak_val){0};
			ak_retain_val(k, kk);
			s->keys.data[i] = k;
		}
		s->keys.len = n;
		return true;
	}
	if (n && !s->over_path && s->key_fields) {
		ak_val *vals = ak_arr_vals(list);
		ak_kind kk = s->key_kind;
		if (s->key_nf == 1) {
			uint16_t f0 = s->key_fields[0];
			for (uint32_t i = 0; i < n; i++) {
				ak_struct *item = vals[i].p;
				ak_val k = item ? item->f[f0] : (ak_val){0};
				ak_retain_val(k, kk);
				s->keys.data[i] = k;
			}
		} else {
			for (uint32_t i = 0; i < n; i++) {
				ak_val v = vals[i];
				for (uint16_t j = 0; j < s->key_nf; j++) {
					ak_struct *st = v.p;
					if (!st) break;
					v = st->f[s->key_fields[j]];
				}
				ak_retain_val(v, kk);
				s->keys.data[i] = v;
			}
		}
		s->keys.len = n;
		return true;
	}
	for (uint32_t i = 0; i < n; i++) {
		ak_val k = s->over_path ? ak_fsrc_key(&s->src, list, i, s->key_kind) : key_of(s, ak_arr_vals(list)[i], i);
		if (ak_error_pending()) {
			for (uint32_t j = 0; j < s->keys.len; j++) ak_release_val(s->keys.data[j], s->key_kind);
			s->keys.len = 0;
			return false;
		}
		s->keys.data[s->keys.len++] = k;
	}
	return true;
}

static inline void row_sync(for_t *s, ak_row *rw, ak_val it, ak_kind ik, uint32_t i, bool same_idx) {
	if (s->over_path) {
		ak_vm_acc_row_set(rw->item_acc, it, ik);
		if (!same_idx) ak_vm_cell_set(rw->cell_index, (ak_val){.i = i});
	} else {
		ak_vm_cell_update(rw->cell_item, it, ik);
		if (!same_idx) ak_vm_cell_set(rw->cell_index, (ak_val){.i = i});
	}
}

// reconcile makes the rows list's, keyed by s->keys.
static void reconcile(for_t *s, ak_arr *list) {
	ak_view *f = s->f;
	ak_ui_root *r = f->r;
	ak_kind ik = list ? ak_arr_kind(list) : AK_K_INT;
	uint32_t n = list ? list->len : 0;
	uint32_t old_n = s->rows.len;
	ak_val *vals = list ? ak_arr_vals(list) : NULL;

	// Fast path 1: empty -> empty.
	if (old_n == 0 && n == 0) {
		s->keys.len = 0;
		return;
	}

	// Fast path 2: clear all rows.
	if (n == 0) {
		s->gone.len = 0;
		ak_vec_reserve(&s->gone, old_n);
		for (uint32_t i = 0; i < old_n; i++) {
			ak_row *rw = &s->rows.data[i];
			if (rw->el) {
				ak_view_take_out(rw->el, true);
				s->gone.data[s->gone.len++] = rw->el;
			}
			ak_row_free(rw, s->key_kind);
		}
		ak_view_unlink_many(f, s->gone.data, s->gone.len);
		s->gone.len = 0;
		s->rows.len = 0;
		s->keys.len = 0;
		return;
	}

	// Fast path 3: fresh create from empty.
	if (old_n == 0) {
		ak_vec_reserve(&s->rows, n);
		ak_view_kids_reserve(f, n);
		f->kids.len = 0;
		ak_effect *eff = s->over_path ? ak_current_effect() : NULL;
		for (uint32_t i = 0; i < n; i++) {
			ak_val it = vals[i];
			ak_val k = s->keys.data[i];
			ak_row rw = {.key = k, .hash = (uint32_t)ak_val_hash(k, s->key_kind), .old = -1};
			if (s->over_path) ak_row_make_at(&rw, r, s->row, s->path, s->owner, s->src.acc, eff, it, ik, i, s->key_kind);
			else ak_row_make(&rw, r, s->row, s->path, s->owner, it, ik, i, s->key_kind);
			s->rows.data[s->rows.len++] = rw;
			if (rw.el) {
				f->kids.data[f->kids.len++] = rw.el;
				rw.el->parent = f;
				ak_view_placed(rw.el);
				ak_view_inherit_dir(f, rw.el);
			}
		}
		s->keys.len = 0;
		ak_view_mark_kids(f);
		bool counting = false;
		uint32_t at = 0;
		for (uint32_t i = 0; i < n; i++) {
			ak_view *el = s->rows.data[i].el;
			if (!el) continue;
			if (!counting) at = ak_view_native_start(el), counting = true;
			ak_view_attach_native_at(el, at);
			at += ak_view_native_count(el);
		}
		return;
	}

	// Trim common prefix and common suffix.
	uint32_t min_n = old_n < n ? old_n : n;
	uint32_t head = 0;
	while (head < min_n && ak_val_eq(s->rows.data[head].key, s->keys.data[head], s->key_kind)) head++;
	uint32_t tail = 0;
	while (tail < old_n - head && tail < n - head &&
	       ak_val_eq(s->rows.data[old_n - 1 - tail].key, s->keys.data[n - 1 - tail], s->key_kind))
		tail++;

	// Fast path 4: identical key order.
	if (head == old_n && head == n) {
		for (uint32_t i = 0; i < n; i++) {
			ak_release_val(s->keys.data[i], s->key_kind);
			row_sync(s, &s->rows.data[i], vals[i], ik, i, true);
		}
		s->keys.len = 0;
		return;
	}

	// Fast path 5: pure append at end.
	if (head == old_n && n > old_n) {
		for (uint32_t i = 0; i < old_n; i++) {
			ak_release_val(s->keys.data[i], s->key_kind);
			row_sync(s, &s->rows.data[i], vals[i], ik, i, true);
		}
		ak_vec_reserve(&s->rows, n);
		ak_view_kids_reserve(f, f->kids.len + (n - old_n));
		ak_effect *eff = s->over_path ? ak_current_effect() : NULL;
		for (uint32_t i = old_n; i < n; i++) {
			ak_val it = vals[i];
			ak_val k = s->keys.data[i];
			ak_row rw = {.key = k, .hash = (uint32_t)ak_val_hash(k, s->key_kind), .old = -1};
			if (s->over_path) ak_row_make_at(&rw, r, s->row, s->path, s->owner, s->src.acc, eff, it, ik, i, s->key_kind);
			else ak_row_make(&rw, r, s->row, s->path, s->owner, it, ik, i, s->key_kind);
			s->rows.data[s->rows.len++] = rw;
			if (rw.el) {
				f->kids.data[f->kids.len++] = rw.el;
				rw.el->parent = f;
				ak_view_placed(rw.el);
				ak_view_inherit_dir(f, rw.el);
			}
		}
		s->keys.len = 0;
		ak_view_mark_kids(f);
		bool counting = false;
		uint32_t at = 0;
		for (uint32_t i = old_n; i < n; i++) {
			ak_view *el = s->rows.data[i].el;
			if (!el) continue;
			if (!counting) at = ak_view_native_start(el), counting = true;
			ak_view_attach_native_at(el, at);
			at += ak_view_native_count(el);
		}
		return;
	}

	// Fast path 6: pure removal (truncate or middle remove).
	if (head + tail == n && old_n > n) {
		for (uint32_t i = 0; i < head; i++) {
			ak_release_val(s->keys.data[i], s->key_kind);
			row_sync(s, &s->rows.data[i], vals[i], ik, i, true);
		}
		uint32_t del_end = old_n - tail;
		for (uint32_t j = 0; j < tail; j++) {
			uint32_t ni = head + j;
			ak_release_val(s->keys.data[ni], s->key_kind);
			row_sync(s, &s->rows.data[del_end + j], vals[ni], ik, ni, false);
		}
		s->gone.len = 0;
		ak_vec_reserve(&s->gone, del_end - head);
		for (uint32_t i = head; i < del_end; i++) {
			ak_row *rw = &s->rows.data[i];
			if (rw->el) {
				ak_view_take_out(rw->el, true);
				s->gone.data[s->gone.len++] = rw->el;
			}
			ak_row_free(rw, s->key_kind);
		}
		ak_view_unlink_many(f, s->gone.data, s->gone.len);
		s->gone.len = 0;
		if (tail) memmove(s->rows.data + head, s->rows.data + del_end, tail * sizeof(ak_row));
		s->rows.len = n;
		s->keys.len = 0;
		return;
	}

	// Fast path 7: pure middle/head insert.
	if (head + tail == old_n && n > old_n) {
		for (uint32_t i = 0; i < head; i++) {
			ak_release_val(s->keys.data[i], s->key_kind);
			row_sync(s, &s->rows.data[i], vals[i], ik, i, true);
		}
		uint32_t added = n - old_n;
		ak_vec_reserve(&s->rows, n);
		memmove(s->rows.data + head + added, s->rows.data + head, tail * sizeof(ak_row));
		ak_effect *eff = s->over_path ? ak_current_effect() : NULL;
		for (uint32_t i = head; i < head + added; i++) {
			ak_val it = vals[i];
			ak_val k = s->keys.data[i];
			ak_row rw = {.key = k, .hash = (uint32_t)ak_val_hash(k, s->key_kind), .old = -1};
			if (s->over_path) ak_row_make_at(&rw, r, s->row, s->path, s->owner, s->src.acc, eff, it, ik, i, s->key_kind);
			else ak_row_make(&rw, r, s->row, s->path, s->owner, it, ik, i, s->key_kind);
			s->rows.data[i] = rw;
		}
		s->rows.len = n;
		for (uint32_t i = head + added; i < n; i++) {
			ak_release_val(s->keys.data[i], s->key_kind);
			row_sync(s, &s->rows.data[i], vals[i], ik, i, false);
		}
		s->keys.len = 0;
		f->kids.len = 0;
		ak_view_kids_reserve(f, n);
		for (uint32_t i = 0; i < n; i++) {
			ak_view *el = s->rows.data[i].el;
			if (!el) continue;
			f->kids.data[f->kids.len++] = el;
			if (i >= head && i < head + added) {
				el->parent = f;
				ak_view_placed(el);
				ak_view_inherit_dir(f, el);
			}
		}
		ak_view_mark_kids(f);
		bool counting = false;
		uint32_t at = 0;
		for (uint32_t i = head; i < head + added; i++) {
			ak_view *el = s->rows.data[i].el;
			if (!el) continue;
			if (!counting) at = ak_view_native_start(el), counting = true;
			ak_view_attach_native_at(el, at);
			at += ak_view_native_count(el);
		}
		return;
	}

	// Fast path 8: pure 2-row swap (a = head, b = n - 1 - tail).
	if (old_n == n) {
		uint32_t a = head, b = n - 1 - tail;
		if (a < b && ak_val_eq(s->rows.data[a].key, s->keys.data[b], s->key_kind) &&
		    ak_val_eq(s->rows.data[b].key, s->keys.data[a], s->key_kind)) {
			bool pure_swap = true;
			for (uint32_t i = a + 1; i < b; i++) {
				if (!ak_val_eq(s->rows.data[i].key, s->keys.data[i], s->key_kind)) {
					pure_swap = false;
					break;
				}
			}
			if (pure_swap) {
				ak_row tmp = s->rows.data[a];
				s->rows.data[a] = s->rows.data[b];
				s->rows.data[b] = tmp;
				for (uint32_t i = 0; i < n; i++) {
					ak_release_val(s->keys.data[i], s->key_kind);
					row_sync(s, &s->rows.data[i], vals[i], ik, i, i != a && i != b);
				}
				s->keys.len = 0;
				ak_view *ela = s->rows.data[a].el;
				ak_view *elb = s->rows.data[b].el;
				if (ela) ak_view_detach_native(ela);
				if (elb) ak_view_detach_native(elb);
				if (f->kids.len == n && ela && elb) {
					f->kids.data[a] = ela;
					f->kids.data[b] = elb;
				} else {
					f->kids.len = 0;
					ak_view_kids_reserve(f, n);
					for (uint32_t i = 0; i < n; i++)
						if (s->rows.data[i].el) f->kids.data[f->kids.len++] = s->rows.data[i].el;
				}
				ak_view_mark_kids(f);
				if (ela) ak_view_attach_native_at(ela, ak_view_native_start(ela));
				if (elb) ak_view_attach_native_at(elb, ak_view_native_start(elb));
				return;
			}
		}
	}

	// General path: hash only the unmatched middle old rows [head, old_end).
	uint32_t old_end = old_n - tail;
	uint32_t new_end = n - tail;
	uint32_t old_mid = old_end - head;
	uint32_t need = 16;
	while (need < old_mid * 2) need *= 2;
	if (s->table_cap < need) {
		ak_free(s->table);
		s->table = ak_alloc(need * sizeof(uint32_t));
		s->table_cap = need;
	} else {
		memset(s->table, 0, s->table_cap * sizeof(uint32_t));
	}
	s->taken.len = 0;
	ak_vec_reserve(&s->taken, old_n);
	s->taken.len = old_n;
	memset(s->taken.data, 0, old_n);
	for (uint32_t i = 0; i < head; i++) {
		s->rows.data[i].old = i;
		s->taken.data[i] = 1;
	}
	for (uint32_t i = head; i < old_end; i++) {
		ak_row *rw = &s->rows.data[i];
		rw->old = i;
		uint32_t j = rw->hash & (s->table_cap - 1);
		while (s->table[j]) j = (j + 1) & (s->table_cap - 1);
		s->table[j] = i + 1;
	}
	for (uint32_t i = old_end; i < old_n; i++) {
		s->rows.data[i].old = i;
		s->taken.data[i] = 1;
	}
	s->next.len = 0;
	ak_vec_reserve(&s->next, n);
	for (uint32_t i = 0; i < head; i++) {
		ak_row rw = s->rows.data[i];
		ak_release_val(s->keys.data[i], s->key_kind);
		row_sync(s, &rw, vals[i], ik, i, true);
		s->next.data[s->next.len++] = rw;
	}
	ak_effect *eff = s->over_path ? ak_current_effect() : NULL;
	for (uint32_t i = head; i < new_end; i++) {
		ak_val it = vals[i];
		ak_val k = s->keys.data[i];
		uint32_t hash = (uint32_t)ak_val_hash(k, s->key_kind);
		uint32_t o = find_old(s, k, hash);
		if (o != UINT32_MAX) {
			s->taken.data[o] = 1;
			ak_row rw = s->rows.data[o];
			ak_release_val(k, s->key_kind);
			row_sync(s, &rw, it, ik, i, o == i);
			s->next.data[s->next.len++] = rw;
			continue;
		}
		ak_row rw = {.key = k, .hash = hash, .old = -1};
		if (s->over_path) ak_row_make_at(&rw, r, s->row, s->path, s->owner, s->src.acc, eff, it, ik, i, s->key_kind);
		else ak_row_make(&rw, r, s->row, s->path, s->owner, it, ik, i, s->key_kind);
		s->next.data[s->next.len++] = rw;
	}
	for (uint32_t j = 0; j < tail; j++) {
		uint32_t oi = old_end + j;
		uint32_t ni = new_end + j;
		ak_row rw = s->rows.data[oi];
		ak_release_val(s->keys.data[ni], s->key_kind);
		row_sync(s, &rw, vals[ni], ik, ni, oi == ni);
		s->next.data[s->next.len++] = rw;
	}
	s->keys.len = 0;  // released, or the new rows'

	// Removed rows: each destroyed and its row freed, in order; then out
	// of the fragment's kids and their boxes' parent, all at once.
	s->gone.len = 0;
	for (uint32_t i = head; i < old_end; i++) {
		if (s->taken.data[i]) continue;
		ak_row *rw = &s->rows.data[i];
		if (rw->el) {
			ak_view_take_out(rw->el, true);
			ak_vec_push(&s->gone, rw->el);
		}
		ak_row_free(rw, s->key_kind);
	}
	ak_view_unlink_many(f, s->gone.data, s->gone.len);
	s->gone.len = 0;
	// Kept rows on the longest increasing run of old positions stay put;
	// the others move.
	lis(s);
	for (uint32_t i = 0; i < s->next.len; i++) {
		ak_row *rw = &s->next.data[i];
		if (rw->old >= 0 && !s->stay.data[i] && rw->el) ak_view_detach_native(rw->el);
	}
	// The fragment's children, in the new order: the kept rows' views
	// keep their references, the new ones' pass to it.
	f->kids.len = 0;
	ak_view_kids_reserve(f, s->next.len);
	for (uint32_t i = 0; i < s->next.len; i++) {
		ak_row *rw = &s->next.data[i];
		if (!rw->el) continue;
		f->kids.data[f->kids.len++] = rw->el;
		if (rw->old < 0) {
			rw->el->parent = f;
			ak_view_placed(rw->el);
			ak_view_inherit_dir(f, rw->el);
		}
	}
	ak_view_mark_kids(f);
	// In order, so each row's views go after the row before's: where the
	// first goes is found once, then counted on (not walked for each,
	// which made n new rows cost n²).
	bool counting = false;
	uint32_t at = 0;
	for (uint32_t i = 0; i < s->next.len; i++) {
		ak_row *rw = &s->next.data[i];
		if (!rw->el) continue;
		if (rw->old < 0 || !s->stay.data[i]) {
			if (!counting) at = ak_view_native_start(rw->el), counting = true;
			ak_view_attach_native_at(rw->el, at);
		}
		if (counting) at += ak_view_native_count(rw->el);
	}
	// Swap next and rows buffers so the backing array is reused.
	ak_row *old_data = s->rows.data;
	uint32_t old_cap = s->rows.cap;
	s->rows.data = s->next.data, s->rows.len = s->next.len, s->rows.cap = s->next.cap;
	s->next.data = old_data, s->next.len = 0, s->next.cap = old_cap;
}

typedef struct {
	for_t *s;
	ak_arr *list;
} rec_ctx;

static void reconcile_fn(void *ctx) {
	rec_ctx *c = ctx;
	if (c->s->over_path || item_keys(c->s, c->list)) reconcile(c->s, c->list);
}

// for_path_run follows the order of a path's items: the length, and the
// keys (a field path's signal, or what a key's function reads of each
// item), not the items; then reconciles, untracked.
static void for_path_run(for_t *s) {
	if (ak_fsrc_follow(&s->src) < 0) {
		raise_in_run();
		return;
	}
	ak_arr *list = ak_fsrc_items(&s->src);
	if (ak_error_pending()) {
		raise_in_run();
		return;
	}
	if (!item_keys(s, list)) {
		ak_release(list);
		raise_in_run();
		return;
	}
	rec_ctx c = {s, list};
	ak_untrack(reconcile_fn, &c);
	ak_release(list);
	if (ak_error_pending()) raise_in_run();
}

static void for_run(void *ctx) {
	for_t *s = ctx;
	if (s->over_path) {
		for_path_run(s);
		return;
	}
	ak_val v = ak_call(s->items, NULL, 0);
	if (ak_error_pending()) {
		raise_in_run();
		return;
	}
	rec_ctx c = {s, v.p};
	ak_untrack(reconcile_fn, &c);
	ak_release(v.p);
	if (ak_error_pending()) raise_in_run();
}

static void for_drop(void *ctx) {
	for_t *s = ctx;
	for (uint32_t i = 0; i < s->rows.len; i++) ak_row_free(&s->rows.data[i], s->key_kind);
	ak_vec_free(&s->rows);
	ak_vec_free(&s->next);
	ak_vec_free(&s->taken);
	ak_vec_free(&s->tails);
	ak_vec_free(&s->prev);
	ak_vec_free(&s->stay);
	ak_vec_free(&s->gone);
	ak_vec_free(&s->keys);
	ak_free(s->table);
	ak_free(s->key_fields);
	if (s->over_path) ak_fsrc_free(&s->src);
	ak_release(s->f);
	ak_release(s->items);
	ak_release(s->key);
	ak_release(s->row);
	ak_path_release(s->path);
	if (s->owner) ak_owner_release(s->owner);
	ak_free(s);
}

static ak_view *for_new(ak_closure *items, ak_closure *key, void *acc, ak_val pkey, ak_closure *row, ak_kind key_kind) {
	ak_view *f = ak_frag_new();
	for_t *s = ak_alloc(sizeof *s);
	s->f = ak_retain(f);
	s->items = ak_retain(items);
	if (key && ((ak_obj *)key)->tag == AK_TAG_STR) {
		ak_str *kf = (ak_str *)key;
		s->key_nf = (uint16_t)(kf->len / 3);
		s->key_fields = ak_alloc(sizeof(uint16_t) * (s->key_nf ? s->key_nf : 1));
		for (uint16_t j = 0; j < s->key_nf; j++)
			s->key_fields[j] = (uint16_t)((uint8_t)kf->data[3 * j + 1] | (uint8_t)kf->data[3 * j + 2] << 8);
	} else {
		s->key = ak_retain(key);
	}
	s->row = ak_retain(row);
	s->key_kind = key || pkey.p ? key_kind : AK_K_INT;
	if (acc) {
		s->over_path = true;
		ak_fsrc_init(&s->src, acc, pkey);
	}
	s->owner = creator();
	s->path = ak_path_capture();
	s->info = (ak_comp_info){.drop = for_drop, .label = "For"};
	ak_effect_new(for_run, s, AK_EFFECT_RENDER, &s->info);
	return f;
}

ak_view *ak_ui_for(ak_closure *items, ak_closure *key, ak_closure *row, ak_kind key_kind) { return for_new(items, key, NULL, (ak_val){0}, row, key_kind); }

ak_view *ak_ui_for_path(void *acc, ak_val key, ak_closure *row, ak_kind key_kind) { return for_new(NULL, NULL, acc, key, row, key_kind); }

// ---- Contexts ----

// Context keys are names, interned: the name's string is the key's
// address.
static AK_VEC(ak_str *) keys;

static const void *key_addr(ak_str *name) {
	for (uint32_t i = 0; i < keys.len; i++)
		if (ak_str_eq(keys.data[i], name)) return keys.data[i];
	ak_str *k = ak_str_new(name->data, name->len);
	ak_make_immortal(k);
	ak_vec_push(&keys, k);
	return k;
}

static void release_ctx(void *p) { ak_release(p); }

void ak_ui_provide(ak_str *key, ak_val value) {
	ak_owner *o = ak_current_owner();
	if (!o) ak_panic("ui: provide outside a component");
	ak_owner_set_context(o, key_addr(key), ak_retain(value.p));
	ak_on_cleanup(release_ctx, value.p);
}

ak_val ak_ui_use(ak_str *key) {
	void *v = NULL;
	if (!ak_context_lookup(key_addr(key), &v)) return (ak_val){0};
	return (ak_val){.p = ak_retain(v)};
}

// ---- Tasks ----

typedef struct {
	ak_closure *c;
	bool started;
	ak_comp_info info;
} task_t;

static void task_run(void *ctx) {
	task_t *t = ctx;
	if (t->started) return;
	t->started = true;
	void *tok = ak_untrack_begin();
	ak_val v = ak_call(t->c, NULL, 0);
	ak_untrack_end(tok);
	if (ak_error_pending()) {
		raise_in_run();
		return;
	}
	ak_release(v.p);  // the task's future: it runs on its own, owned here
}

static void task_drop(void *ctx) {
	task_t *t = ctx;
	ak_release(t->c);
	ak_free(t);
}

// ak_ui_task starts c in a user effect: once the component is built (at
// the end of the batch that builds it), owned by the effect's owner, so
// disposing the component cancels the task.
void ak_ui_task(ak_closure *c) {
	task_t *t = ak_alloc(sizeof *t);
	t->c = ak_retain(c);
	t->info = (ak_comp_info){.drop = task_drop, .label = "task"};
	ak_effect_new(task_run, t, AK_EFFECT_USER, &t->info);
}

// ---- Loaders ----
//
// let x = load f(…) is a loader of one call; let x = load (f(…), g(…))
// one of several (RFC 0017's groups), each a slot. A slot is an effect
// that calls its thunk, tracked, so it runs again when what its call's
// arguments read changes, and only then: each call keeps its own
// dependencies. A user effect: it first runs once the component is built
// (the thunk reads the component's values, set after the load is made).
// The thunk starts the call as a task under the effect's owner; the next
// run disposes that owner first, which cancels the last task.
//
// The loader holds what it shows (RFC 0014): it's pending only before
// its first answer; a run after that keeps the case it's in (ready with
// the last value, or failed) until it answers, and an answer equal to
// the last changes nothing. A slot's answer is held until no slot is
// running; then the loader lands them all in one batch (a group's value
// the tuple combine makes of its slots' answers): it's ready once every
// slot answered once, failed while one's last run failed (the first in
// source order), and its value is kept through a failure. What it shows
// is in two signals and a cell: node (the state and the error: what a
// match follows), written only when they change; busy (whether a slot
// runs, what .loading follows), written as that starts and ends; and
// shown, a cell of the shown value (what .value and a .ready arm's
// payload read, by their paths: rfcs/0013), made with the first answer.
//
// What it shows is its answer with its layers applied (RFC 0017,
// x.optimistic(f)): each layer a value function, applied in the order
// they were made, its result kept (out) so that one that goes re-applies
// only those above it. Shown is written once per change, with the cell's
// compare: what reads the paths a layer changed runs again, nothing
// else. A layer goes at the first of: the answer (or failure) that lands
// a run that was in flight when it was made or started after (wait: that
// run's number), in the batch that shows it; a throw out of the task
// that made it (its owner's cleanup sees the task's future failed); the
// end of that task with no run in flight or due (optimistic-unconfirmed).
// No layers: one test of an empty stack.

typedef struct ak_layer ak_layer;

// What await reload … waits for: the loads it reached, left of them
// to answer; its future resolves as the last one does. Held by each
// loader it waits for.
typedef struct {
	uint32_t rc, left;
	ak_future *f;  // retained
} reload_wait;

typedef struct {
	reload_wait *w;
	uint32_t run;  // the run whose landing it waits for
} loader_wait;

struct ak_loader;

// A slot: one call of a load, with its own effect, run and answer.
typedef struct ak_lslot {
	struct ak_loader *l;  // borrowed: the loader holds its slots
	ak_node again;        // written by reload, read by each run
	ak_effect *eff;       // borrowed: NULL once disposed
	ak_closure *thunk;
	ak_future *fut;       // its run's task, while it's in flight
	bool running;
	bool has;             // answered once: value is its latest answer
	bool fresh;           // its answer changed since the loader last landed
	bool held;            // answered, and held for a sibling still running (long-hold)
	uint8_t kind;
	ak_val value;
	void *error;          // its last run failed with it (NULL: answered)
	// reload f(…): a slot whose thunk said its key (the function its call
	// calls) is in that key's list in the registry, with its arguments'
	// latest values, which reload compares.
	int64_t key;          // 0: not registered
	uint32_t nargs;
	ak_val *args;         // retained, each of its kind
	uint8_t *kinds;
	struct ak_lslot *rnext, *rprev;
	ak_comp_info info;
} ak_lslot;

typedef struct ak_loader {
	ak_opaque h;
	ak_node node;    // state and error
	ak_node busy;    // a slot is running
	uint8_t state;   // AK_LOAD_*
	uint8_t kind;    // the value's kind, once one came
	bool running;    // a slot is running
	uint32_t runs;   // the runs its slots started: the number of the last
	uint32_t live;   // its slots not yet disposed
	ak_val value;    // the latest answer (kept while it runs again, and once it fails)
	void *shown;     // the cell of what it shows: value, layered (NULL before the first answer)
	void *error;     // when failed
	ak_closure *combine;  // a group's: its slots' answers -> the tuple; NULL for one call
	AK_VEC(ak_layer *) layers;  // optimistic changes, oldest first: each retained
	AK_VEC(loader_wait) waits;  // the reloads waiting for it to land
	// Diagnostics (ak_diag_enabled): the load whose answer made the
	// content this one is in, until its first run says what it read
	// (load-waterfall); the timer of a hold, while it runs holding the
	// last answer or a slot's answer for a sibling (long-hold).
	struct ak_loader *cause;
	uint64_t hold;
	uint32_t nslots;
	ak_lslot slots[];
} ak_loader;

// A layer: x.optimistic(f). Held by its loader's stack and by the task
// that made it (its owner's cleanup), or the ready queue's check of
// synchronous code; freed when both let go.
struct ak_layer {
	uint32_t rc;
	uint32_t wait;      // the run whose landing takes it out
	ak_loader *l;       // borrowed: NULL once it went
	ak_closure *f;      // T -> T; NULL once it went
	ak_val out;         // what it shows: f of what's under it (the loader's kind)
	ak_future *task;    // the task that made it (retained); NULL: synchronous code
};

// A hold this long, with nothing reading .loading, is said (long-hold):
// time the user waits, on asuka test's virtual clock a test's.
#define AK_LONG_HOLD_NS (2 * 1000000000LL)

// The load whose answer is being written, while what it shows is made.
static ak_loader *answering;
// The slot whose thunk is running: what load.key records into.
static ak_lslot *keying;

enum { AK_LOAD_PENDING, AK_LOAD_READY, AK_LOAD_FAILED };

typedef struct {
	ak_lslot *s;    // its loader retained
	ak_future *f;   // retained
} loader_ticket;

static void hold_end(ak_loader *l);
static void loader_describe(void *ctx, char *buf, size_t n);
static const void *loader_site(void *ctx);
static void registry_remove(ak_lslot *s);
static void waits_settle(ak_loader *l, uint32_t run, bool all);

static void layer_release(ak_layer *y) {
	if (--y->rc) return;
	ak_release(y->task);
	ak_free(y);
}

// layer_off lets go of what a layer shows: it's no longer its loader's.
static void layer_off(ak_layer *y, ak_kind k) {
	y->l = NULL;
	ak_release(y->f);
	y->f = NULL;
	ak_release_val(y->out, k);
	y->out = (ak_val){0};
}

// layers_clear takes every layer off (the loader went).
static void layers_clear(ak_loader *l) {
	for (uint32_t i = 0; i < l->layers.len; i++) {
		layer_off(l->layers.data[i], (ak_kind)l->kind);
		layer_release(l->layers.data[i]);
	}
	l->layers.len = 0;
}

static void slot_free(ak_lslot *s) {
	registry_remove(s);
	ak_signal_drop(&s->again);
	ak_release_val(s->value, (ak_kind)s->kind);
	if (s->error) ak_release(s->error);
	if (s->fut) ak_release(s->fut);
	if (s->thunk) ak_release(s->thunk);
	for (uint32_t i = 0; i < s->nargs; i++) ak_release_val(s->args[i], (ak_kind)s->kinds[i]);
	ak_free(s->args);
	ak_free(s->kinds);
}

static void loader_drop(ak_opaque *o) {
	ak_loader *l = (ak_loader *)o;
	hold_end(l);
	layers_clear(l);
	ak_vec_free(&l->layers);
	waits_settle(l, 0, true);
	ak_vec_free(&l->waits);
	for (uint32_t i = 0; i < l->nslots; i++) slot_free(&l->slots[i]);
	if (l->cause) ak_release(l->cause);
	ak_signal_drop(&l->node);
	ak_signal_drop(&l->busy);
	ak_release_val(l->value, (ak_kind)l->kind);
	if (l->shown) ak_release(l->shown);
	if (l->error) ak_release(l->error);
	if (l->combine) ak_release(l->combine);
}

// loader_busy writes busy when whether a slot runs changed.
static void loader_busy(ak_loader *l) {
	bool on = false;
	for (uint32_t i = 0; i < l->nslots && !on; i++) on = l->slots[i].running;
	if (l->running == on) return;
	l->running = on;
	ak_signal_write(&l->busy);
}

// layer_apply runs y's f on v (borrowed), untracked: its value in *out
// (owned), false when it threw (the error pending).
static bool layer_apply(ak_layer *y, ak_val v, ak_val *out) {
	void *tok = ak_untrack_begin();
	ak_val r = ak_call(y->f, &v, 1);
	ak_untrack_end(tok);
	if (ak_error_pending()) return false;
	*out = r;
	return true;
}

// loader_show writes what the loader shows: its answer with its layers
// applied again from the from-th (those below keep their outs). A layer
// whose f throws on what's under it now goes: the change no longer
// applies to what the load says. One write of shown, compared.
static void loader_show(ak_loader *l, uint32_t from) {
	ak_kind k = (ak_kind)l->kind;
	ak_val v = from ? l->layers.data[from - 1]->out : l->value;
	uint32_t j = from;
	for (uint32_t i = from; i < l->layers.len; i++) {
		ak_layer *y = l->layers.data[i];
		ak_val nv;
		if (!layer_apply(y, v, &nv)) {
			ak_release(ak_error_take());
			layer_off(y, k);
			layer_release(y);
			continue;
		}
		ak_release_val(y->out, k);
		y->out = nv;
		v = nv;
		l->layers.data[j++] = y;
	}
	l->layers.len = j;
	ak_retain_val(v, k);
	if (!l->shown) l->shown = ak_vm_cell_new(v, k, NULL).p;
	else ak_vm_cell_set(l->shown, v);
}

// layers_settle takes out the layers a landing confirms: those waiting
// for its run or an earlier one. Whether any went.
static bool layers_settle(ak_loader *l, uint32_t run) {
	if (AK_LIKELY(!l->layers.len)) return false;
	uint32_t j = 0;
	bool gone = false;
	for (uint32_t i = 0; i < l->layers.len; i++) {
		ak_layer *y = l->layers.data[i];
		if (y->wait <= run) {
			layer_off(y, (ak_kind)l->kind);
			layer_release(y);
			gone = true;
			continue;
		}
		l->layers.data[j++] = y;
	}
	l->layers.len = j;
	return gone;
}

// loader_value takes v (owned, of kind k) as the loader's answer: shown
// again when it changed or the layers did (relayer).
static void loader_value(ak_loader *l, ak_val v, ak_kind k, bool relayer) {
	if (l->state != AK_LOAD_PENDING && l->kind == k && ak_val_eq(l->value, v, k)) {
		ak_release_val(v, k);
		if (relayer) loader_show(l, 0);
		return;
	}
	ak_release_val(l->value, (ak_kind)l->kind);
	l->kind = (uint8_t)k;
	l->value = v;
	loader_show(l, 0);
}

// loader_state sets the state and the error (err borrowed): node is
// written only when they change (an error equal to the one shown isn't
// news).
static void loader_state(ak_loader *l, uint8_t state, void *err) {
	if (state == l->state && (state != AK_LOAD_FAILED || (l->error && err && ak_val_eq((ak_val){.p = l->error}, (ak_val){.p = err}, AK_K_REF)))) return;
	if (l->error) ak_release(l->error);
	l->error = err ? ak_retain(err) : NULL;
	l->state = state;
	ak_signal_write(&l->node);
}

// loader_land shows what the slots answered, once none is running: in
// one batch, with the layers it confirms gone and the reloads waiting
// for it told.
static void loader_land(ak_loader *l) {
	ak_batch_begin();
	loader_busy(l);
	hold_end(l);
	bool gone = layers_settle(l, l->runs);
	bool all = true, changed = false;
	void *err = NULL;
	for (uint32_t i = 0; i < l->nslots; i++) {
		ak_lslot *s = &l->slots[i];
		all = all && s->has;
		if (!err && s->error) err = s->error;
		changed = changed || s->fresh;
		s->fresh = s->held = false;
	}
	if (all && (changed || l->state == AK_LOAD_PENDING)) {
		if (!l->combine) {
			ak_lslot *s = &l->slots[0];
			ak_retain_val(s->value, (ak_kind)s->kind);
			loader_value(l, s->value, (ak_kind)s->kind, gone);
		} else {
			ak_val args[16], *a = l->nslots <= 16 ? args : ak_alloc(sizeof(ak_val) * l->nslots);
			for (uint32_t i = 0; i < l->nslots; i++) a[i] = l->slots[i].value;
			void *tok = ak_untrack_begin();
			ak_val t = ak_call(l->combine, a, l->nslots);
			ak_untrack_end(tok);
			if (a != args) ak_free(a);
			if (ak_error_pending()) ak_raise(ak_error_take());
			else loader_value(l, t, (ak_kind)l->kind, gone);
		}
	} else if (gone) {
		loader_show(l, 0);
	}
	if (err) loader_state(l, AK_LOAD_FAILED, err);
	else if (all) loader_state(l, AK_LOAD_READY, NULL);
	ak_batch_end();
	waits_settle(l, l->runs, false);
}

// waterfall checks a load's first run, made in what another's answer
// showed (l->cause): its arguments, read now, don't read that answer, so
// it could have started beside it (load-waterfall).
static bool loader_read_by(ak_loader *l, ak_effect *c) {
	return ak_comp_reads(c, &l->node) || (l->shown && ak_vm_cell_read_by(l->shown, c));
}

static bool loader_read_by_slots(ak_loader *cause, ak_loader *l) {
	for (uint32_t i = 0; i < l->nslots; i++)
		if (l->slots[i].eff && loader_read_by(cause, l->slots[i].eff)) return true;
	return false;
}

static void waterfall(ak_loader *l) {
	ak_loader *cause = l->cause;
	l->cause = NULL;
	if (l->live && cause->live && !loader_read_by_slots(cause, l) && ak_diag_first(loader_site(l), "load-waterfall")) {
		char mine[512], theirs[512], msg[1536];
		loader_describe(l, mine, sizeof mine);
		loader_describe(cause, theirs, sizeof theirs);
		snprintf(msg, sizeof msg, "%s waited for %s, but doesn't use its answer: it could have run at the same time; start it beside it, and pass the result down", mine, theirs);
		const char *where[2] = {mine, theirs};
		ak_diag("load-waterfall", msg, where, 2);
	}
	ak_release(cause);
}

// load_name is the name a load's description gives it ("load of user":
// user), or "it".
static void load_name(const char *desc, char *name, size_t n) {
	snprintf(name, n, "it");
	const char *of = strstr(desc, "load of ");
	if (!of) return;
	of += strlen("load of ");
	size_t k = strcspn(of, " ");
	snprintf(name, n, "%.*s", (int)k, of);
}

// slot_call is the call a group's slot is of, as its thunk's name says
// it ("load of page (api.user)": api.user), or "a call".
static void slot_call(const ak_lslot *s, char *call, size_t n) {
	char d[512];
	snprintf(call, n, "a call");
	if (!s->thunk) return;
	ak_vm_where(s->thunk, NULL, d, sizeof d);
	const char *open = strchr(d, '('), *close = open ? strchr(open, ')') : NULL;
	if (open && close) snprintf(call, n, "%.*s", (int)(close - open - 1), open + 1);
}

// hold_fire: a run has held the last answer, or a slot's answer for a
// sibling, for AK_LONG_HOLD_NS. Nothing reading .loading (busy), nothing
// says so (long-hold).
static void hold_fire(void *ctx) {
	ak_loader *l = ctx;
	l->hold = 0;
	if (!l->running || !l->live || ak_signal_watched(&l->busy) || !ak_diag_first(loader_site(l), "long-hold")) return;
	char me[512], msg[1536], name[64];
	loader_describe(l, me, sizeof me);
	load_name(me, name, sizeof name);
	const ak_lslot *held = NULL, *slow = NULL;
	for (uint32_t i = 0; i < l->nslots; i++) {
		const ak_lslot *s = &l->slots[i];
		if (!held && s->held) held = s;
		if (!slow && s->running) slow = s;
	}
	if (l->combine && held && slow) {
		char hc[128], sc[128];
		slot_call(held, hc, sizeof hc);
		slot_call(slow, sc, sizeof sc);
		snprintf(msg, sizeof msg, "%s has held %s's answer for %lld s, waiting for %s's, with nothing saying so: read %s.loading (dim it, show a ring), or load %s on its own if it needn't land with it", me, hc, AK_LONG_HOLD_NS / 1000000000LL, sc, name, sc);
	} else {
		snprintf(msg, sizeof msg, "%s has shown its last answer for %lld s while loading the next, with nothing saying so: read %s.loading (dim it, show a ring), or show a spinner in its place", me, AK_LONG_HOLD_NS / 1000000000LL, name);
	}
	const char *where[1] = {me};
	ak_diag("long-hold", msg, where, 1);
}

// hold_start times a run that holds what the load shows (its last
// answer, or a slot's for a sibling); hold_end stops it (the load
// landed, or went). The timer holds no reference: the load stops it as
// it goes.
static void hold_start(ak_loader *l) {
	if (!l->hold) l->hold = ak_after(AK_LONG_HOLD_NS, hold_fire, l);
}

static void hold_end(ak_loader *l) {
	if (!l->hold) return;
	ak_timer_cancel(l->hold);
	l->hold = 0;
}

// slot_settle takes a slot's run's end: its answer, its error, or
// nothing for a cancellation; the loader lands once no slot runs.
static void slot_settle(ak_lslot *s, ak_future *f, void *err) {
	ak_loader *l = s->l;
	s->running = false;
	if (f && f->state == AK_FUT_DONE) {
		ak_kind k = (ak_kind)f->kind;
		if (!s->has || s->kind != k || !ak_val_eq(s->value, f->result, k)) {
			ak_retain_val(f->result, k);
			ak_release_val(s->value, (ak_kind)s->kind);
			s->value = f->result;
			s->kind = (uint8_t)k;
			s->fresh = true;
		}
		s->has = true;
		if (s->error) ak_release(s->error), s->error = NULL;
		s->held = true;
	} else {
		void *e = err ? err : (f ? f->error : NULL);
		if (e && !ak_is_cancel(e)) {
			if (s->error) ak_release(s->error);
			s->error = ak_retain(e);
		}
	}
	for (uint32_t i = 0; i < l->nslots; i++) {
		if (l->slots[i].running) {
			// Held for a sibling; while pending, the load says it's loading.
			if (AK_UNLIKELY(ak_diag_enabled) && l->state != AK_LOAD_PENDING) hold_start(l);
			return;
		}
	}
	ak_loader *prev = answering;
	// What the answer shows is made in this batch: a load made there
	// waited for this one (load-waterfall).
	if (AK_UNLIKELY(ak_diag_enabled)) answering = l;
	loader_land(l);
	answering = prev;
}

static void slot_done(void *ctx) {
	loader_ticket *t = ctx;
	ak_lslot *s = t->s;
	ak_loader *l = s->l;
	ak_future *f = t->f;
	if (s->fut == f) {  // else a later run replaced it, or it went
		ak_release(s->fut);
		s->fut = NULL;
		slot_settle(s, f, NULL);
	}
	ak_release(f);
	ak_release(l);
	ak_free(t);
}

static void slot_run_fn(void *ctx) {
	ak_lslot *s = ctx;
	ak_loader *l = s->l;
	if (s->fut) ak_release(s->fut), s->fut = NULL;  // cancelled with the owner
	ak_signal_read(&s->again);
	l->runs++;
	ak_lslot *was = keying;
	keying = s;
	ak_val v = ak_call(s->thunk, NULL, 0);
	keying = was;
	if (AK_UNLIKELY(l->cause) && s == &l->slots[l->nslots - 1]) waterfall(l);
	if (ak_error_pending()) {
		void *err = ak_error_take();
		slot_settle(s, NULL, err);
		ak_release(err);
		return;
	}
	ak_future *f = v.p;
	s->fut = ak_retain(f);
	s->running = true;
	loader_busy(l);
	if (AK_UNLIKELY(ak_diag_enabled) && l->state != AK_LOAD_PENDING) hold_start(l);
	loader_ticket *t = ak_alloc(sizeof *t);
	t->s = s;
	ak_retain(l);
	t->f = f;  // the call's reference
	ak_future_wait(f, slot_done, t);
}

static void slot_effect_drop(void *ctx) {
	ak_lslot *s = ctx;
	ak_loader *l = s->l;
	s->eff = NULL;
	if (s->fut) ak_release(s->fut), s->fut = NULL;
	s->running = false;
	// reload reaches it no more.
	registry_remove(s);
	// It never runs again: its thunk goes now, not with the loader, which
	// what the thunk holds may hold.
	ak_release(s->thunk);
	s->thunk = NULL;
	if (--l->live == 0) {
		hold_end(l);
		// No run is in flight once its owner went: none will answer, no
		// layer will be confirmed, and what waits for it counts it
		// answered.
		loader_busy(l);
		layers_clear(l);
		waits_settle(l, 0, true);
	}
	ak_release(l);
}

// loader_describe names a load as its source says it: "Profile's load of
// user at profile.asuka:8" (a group's, by its first call's thunk).
static void loader_describe(void *ctx, char *buf, size_t n) {
	ak_loader *l = ctx;
	ak_closure *t = l->slots[0].thunk;
	if (t && l->combine) {
		char d[512];
		ak_vm_where(t, NULL, d, sizeof d);
		// Profile's load of page (api.user) at …: the group's, not its call's.
		const char *open = strstr(d, " ("), *close = open ? strchr(open, ')') : NULL;
		if (open && close) snprintf(buf, n, "%.*s%s", (int)(open - d), d, close + 1);
		else snprintf(buf, n, "%s", d);
	} else if (t) {
		ak_vm_where(t, NULL, buf, n);
	} else {
		snprintf(buf, n, "a load whose owner went");
	}
}

static const void *loader_site(void *ctx) {
	ak_loader *l = ctx;
	return l->slots[0].thunk ? ak_vm_where_site(l->slots[0].thunk) : (const void *)l;
}

static void slot_describe(void *ctx, char *buf, size_t n) { loader_describe(((ak_lslot *)ctx)->l, buf, n); }

static const void *slot_site(void *ctx) { return loader_site(((ak_lslot *)ctx)->l); }

static ak_loader *loader_new(ak_closure *combine, ak_kind k, ak_closure *const *thunks, uint32_t n) {
	ak_loader *l = ak_opaque_new(AK_TAG_OPAQUE, sizeof *l + sizeof(ak_lslot) * n, loader_drop);
	l->state = AK_LOAD_PENDING;
	l->nslots = n;
	l->live = n;
	if (combine) {
		l->combine = ak_retain(combine);
		l->kind = (uint8_t)k;
	}
	if (AK_UNLIKELY(ak_diag_enabled) && answering && answering != l) l->cause = ak_retain(answering);
	for (uint32_t i = 0; i < n; i++) {
		ak_lslot *s = &l->slots[i];
		s->l = l;
		s->thunk = ak_retain(thunks[i]);
		s->info = (ak_comp_info){.drop = slot_effect_drop, .label = "load", .describe = slot_describe, .site = slot_site};
	}
	for (uint32_t i = 0; i < n; i++) {
		ak_retain(l);  // the slot's effect's
		l->slots[i].eff = ak_effect_new(slot_run_fn, &l->slots[i], AK_EFFECT_USER, &l->slots[i].info);
	}
	return l;
}

ak_val ak_ui_load(ak_closure *thunk) { return (ak_val){.p = loader_new(NULL, AK_K_VOID, &thunk, 1)}; }

ak_val ak_ui_load_group(ak_closure *combine, ak_kind k, ak_closure *const *thunks, uint32_t n) {
	if (!n) ak_panic("ui.load_group: no calls");
	return (ak_val){.p = loader_new(combine, k, thunks, n)};
}

static ak_loader *loader_arg(ak_val v, const char *name) {
	ak_opaque *o = v.p;
	if (!o || o->h.tag != AK_TAG_OPAQUE || o->drop != loader_drop) ak_panic("%s: not a loader", name);
	return (ak_loader *)o;
}

int64_t ak_ui_load_state(ak_val v) {
	ak_loader *l = loader_arg(v, "load.state");
	ak_signal_read(&l->node);
	return l->state;
}

// Whether a slot runs: busy alone, so what reads it doesn't follow the
// value, nor a match it.
bool ak_ui_load_loading(ak_val v) {
	ak_loader *l = loader_arg(v, "load.loading");
	ak_signal_read(&l->busy);
	return l->running;
}

// What it shows, boxed when a scalar; none before the first answer
// (followed by the state, which the first answer writes).
ak_val ak_ui_load_value(ak_val v) {
	ak_loader *l = loader_arg(v, "load.value");
	if (!l->shown) {
		ak_signal_read(&l->node);
		return (ak_val){0};
	}
	ak_val s = ak_vm_cell_get(l->shown, true);
	if (l->kind == AK_K_REF) return s;
	return (ak_val){.p = ak_box_new((ak_kind)l->kind, s)};
}

// An accessor of what it shows (a .ready arm's payload in a view): reads
// through it follow their paths in it.
ak_val ak_ui_load_shown(ak_val v) {
	ak_loader *l = loader_arg(v, "load.shown");
	if (!l->shown) ak_panic("load.shown: the load hasn't answered");
	return ak_vm_acc_cell(l->shown);
}

ak_val ak_ui_load_error(ak_val v) {
	ak_loader *l = loader_arg(v, "load.error");
	ak_signal_read(&l->node);
	return (ak_val){.p = l->error ? ak_retain(l->error) : NULL};
}

// x.reload() runs every call of the load again.
void ak_ui_load_reload(ak_val v) {
	ak_loader *l = loader_arg(v, "load.reload");
	ak_batch_begin();
	for (uint32_t i = 0; i < l->nslots; i++)
		if (l->slots[i].eff) ak_signal_write(&l->slots[i].again);
	ak_batch_end();
}

// due reports whether a slot of l runs, or will (what it read changed,
// or a reload asked it).
static bool due(const ak_loader *l) {
	for (uint32_t i = 0; i < l->nslots; i++) {
		const ak_lslot *s = &l->slots[i];
		if (s->running || (s->eff && ak_effect_stale(s->eff))) return true;
	}
	return false;
}

// ---- Optimistic changes (RFC 0017) ----

// layer_where names where a layer was made, as its closure says it.
static void layer_where(const ak_layer *y, char *buf, size_t n) {
	if (y->f) ak_vm_where(y->f, "optimistic change", buf, n);
	else snprintf(buf, n, "an optimistic change");
}

// layer_end: the task that made y ended (its owner went), or the
// synchronous code that did returned. Gone, it's nothing; failed (or
// cancelled), it's undone; otherwise it goes unless a run is in flight
// or due to confirm it (optimistic-unconfirmed).
static void layer_end(ak_layer *y, bool failed) {
	ak_loader *l = y->l;
	if (!l) return;
	if (!failed && due(l)) return;
	if (!failed && AK_UNLIKELY(ak_diag_enabled) && ak_diag_first(ak_vm_where_site(y->f), "optimistic-unconfirmed")) {
		char where[512], load[512], msg[1536], name[64];
		layer_where(y, where, sizeof where);
		loader_describe(l, load, sizeof load);
		load_name(load, name, sizeof name);
		snprintf(msg, sizeof msg, "an optimistic change of %s went as the code that made it ended, with no run of %s to confirm it: the screen showed it, then took it back; reload what it changed before it ends (await reload …, or %s.reload())", name, name, name);
		const char *at[2] = {where, load};
		ak_diag("optimistic-unconfirmed", msg, at, 2);
	}
	uint32_t i = 0;
	while (i < l->layers.len && l->layers.data[i] != y) i++;
	AK_ASSERT(i < l->layers.len);
	memmove(l->layers.data + i, l->layers.data + i + 1, sizeof(ak_layer *) * (l->layers.len - i - 1));
	l->layers.len--;
	layer_off(y, (ak_kind)l->kind);
	layer_release(y);
	ak_batch_begin();
	loader_show(l, i);
	ak_batch_end();
}

static void layer_task_end(void *ctx) {
	ak_layer *y = ctx;
	layer_end(y, y->task->state != AK_FUT_DONE);
	layer_release(y);
}

static void layer_sync_end(void *ctx) {
	ak_layer *y = ctx;
	layer_end(y, false);
	layer_release(y);
}

static void layer_hold(void *ctx) { ak_on_cleanup(layer_task_end, ctx); }

void ak_ui_load_optimistic(ak_val v, ak_closure *f) {
	ak_owner *owner = NULL;
	ak_future *task = ak_vm_task_current(&owner);
	ak_ui_load_optimistic_in(v, f, task, owner);
}

void ak_ui_load_optimistic_in(ak_val v, ak_closure *f, ak_future *task, ak_owner *owner) {
	ak_loader *l = loader_arg(v, "load.optimistic");
	if (!l->live) return;  // gone: it shows nothing again
	if (l->state != AK_LOAD_READY) {
		if (AK_UNLIKELY(ak_diag_enabled) && ak_diag_first(ak_vm_where_site(f), "optimistic-not-ready")) {
			char where[512], load[512], msg[1536], name[64];
			ak_vm_where(f, "optimistic change", where, sizeof where);
			loader_describe(l, load, sizeof load);
			load_name(load, name, sizeof name);
			snprintf(msg, sizeof msg, "%s isn't ready: there's nothing to show changed (it's %s); change what it shows once it is (match %s { .ready(…) => … })", name, l->state == AK_LOAD_PENDING ? "pending" : "failed", name);
			const char *at[2] = {where, load};
			ak_diag("optimistic-not-ready", msg, at, 2);
		}
		return;
	}
	ak_kind k = (ak_kind)l->kind;
	ak_layer *y = ak_alloc(sizeof *y);
	y->rc = 1;
	y->f = ak_retain(f);
	y->task = NULL;
	// A run in flight confirms it as it lands; else the next one started.
	y->wait = l->running ? l->runs : l->runs + 1;
	ak_val under = l->layers.len ? l->layers.data[l->layers.len - 1]->out : l->value;
	if (!layer_apply(y, under, &y->out)) {
		ak_release(y->f);
		ak_free(y);
		return;  // its error is the caller's
	}
	y->l = l;
	ak_vec_push(&l->layers, y);
	y->rc++;
	if (task && owner) {
		y->task = ak_retain(task);
		ak_with_owner(owner, layer_hold, y);
	} else {
		ak_ready(layer_sync_end, y);
	}
	ak_retain_val(y->out, k);
	ak_vm_cell_set(l->shown, y->out);
}

// ak_ui_load_layers counts a loader's layers: what tests count.
uint32_t ak_ui_load_layers(ak_val v) { return loader_arg(v, "load.layers")->layers.len; }

// ---- reload f(…) (RFC 0017) ----
//
// The registry: every live slot whose thunk said its key (load.key: a
// named function's, the lowering's number for it), in a hash of lists by
// key, intrusive (rnext, rprev), so a slot's entry is made with it and
// costs no allocation after its first run. It's the app's: any root's,
// any window's loads are in it. A group is reached through each of its
// calls, and runs those only.

static struct {
	ak_lslot **heads;  // by key, chained through rnext
	uint32_t cap, n;
} registry;

static uint32_t registry_slot(int64_t key, uint32_t cap) { return (uint32_t)ak_val_hash((ak_val){.i = key}, AK_K_INT) & (cap - 1); }

static void registry_link(ak_lslot *s) {
	ak_lslot **h = &registry.heads[registry_slot(s->key, registry.cap)];
	s->rprev = NULL;
	s->rnext = *h;
	if (*h) (*h)->rprev = s;
	*h = s;
}

static void registry_add(ak_lslot *s, int64_t key) {
	if (registry.n + 1 > registry.cap) {
		uint32_t cap = registry.cap ? registry.cap * 2 : 16;
		ak_lslot **old = registry.heads;
		uint32_t ocap = registry.cap;
		registry.heads = ak_alloc(sizeof(ak_lslot *) * cap);
		memset(registry.heads, 0, sizeof(ak_lslot *) * cap);
		registry.cap = cap;
		for (uint32_t i = 0; i < ocap; i++) {
			for (ak_lslot *x = old[i], *next; x; x = next) {
				next = x->rnext;
				registry_link(x);
			}
		}
		ak_free(old);
	}
	s->key = key;
	registry_link(s);
	registry.n++;
}

static void registry_remove(ak_lslot *s) {
	if (!s->key) return;
	if (s->rprev) s->rprev->rnext = s->rnext;
	else registry.heads[registry_slot(s->key, registry.cap)] = s->rnext;
	if (s->rnext) s->rnext->rprev = s->rprev;
	s->rnext = s->rprev = NULL;
	s->key = 0;
	if (--registry.n == 0) {
		ak_free(registry.heads);
		registry.heads = NULL;
		registry.cap = 0;
	}
}

static void wait_release(reload_wait *w) {
	if (--w->rc) return;
	ak_release(w->f);
	ak_free(w);
}

// wait_done: one of the loads w waits for answered (or went).
static void wait_done(reload_wait *w) {
	if (--w->left == 0 && w->f->state == AK_FUT_PENDING) ak_future_resolve(w->f, (ak_val){0});
	wait_release(w);
}

// waits_settle tells the reloads waiting for run (or an earlier one;
// all: every one) that it landed.
static void waits_settle(ak_loader *l, uint32_t run, bool all) {
	if (AK_LIKELY(!l->waits.len)) return;
	uint32_t j = 0;
	for (uint32_t i = 0; i < l->waits.len; i++) {
		loader_wait lw = l->waits.data[i];
		if (all || lw.run <= run) wait_done(lw.w);
		else l->waits.data[j++] = lw;
	}
	l->waits.len = j;
}

static ak_kind kind_at(const ak_str *kinds, uint32_t i) { return (ak_kind)(kinds && i < kinds->len ? kinds->data[i] - '0' : AK_K_REF); }

void ak_ui_load_key(int64_t key, const ak_str *kinds, const ak_val *args, uint32_t n) {
	ak_lslot *s = keying;
	if (!s || !s->eff) return;
	if (!s->key) registry_add(s, key);
	if (s->nargs != n) {
		for (uint32_t i = 0; i < s->nargs; i++) ak_release_val(s->args[i], (ak_kind)s->kinds[i]);
		ak_free(s->args);
		ak_free(s->kinds);
		s->args = n ? ak_alloc(sizeof(ak_val) * n) : NULL;
		s->kinds = n ? ak_alloc(n) : NULL;
		for (uint32_t i = 0; i < n; i++) s->args[i] = (ak_val){0}, s->kinds[i] = (uint8_t)kind_at(kinds, i);
		s->nargs = n;
	}
	for (uint32_t i = 0; i < n; i++) {
		ak_kind k = (ak_kind)s->kinds[i];
		ak_retain_val(args[i], k);
		ak_release_val(s->args[i], k);
		s->args[i] = args[i];
	}
}

// slot_matches reports whether s's arguments equal args.
static bool slot_matches(const ak_lslot *s, const ak_str *kinds, const ak_val *args, uint32_t n) {
	if (s->nargs != n) return false;
	for (uint32_t i = 0; i < n; i++) {
		if (s->kinds[i] != (uint8_t)kind_at(kinds, i) || !ak_val_eq(s->args[i], args[i], (ak_kind)s->kinds[i])) return false;
	}
	return true;
}

ak_val ak_ui_load_reload_all(int64_t key, bool given, const ak_str *kinds, const ak_val *args, uint32_t n) {
	ak_future *f = ak_future_new(AK_K_VOID);
	reload_wait *w = ak_alloc(sizeof *w);
	w->rc = 1;
	w->left = 1;  // this call's, until it has reached them all
	w->f = ak_retain(f);
	ak_batch_begin();  // they run once all are reached: nothing goes meanwhile
	if (registry.cap) {
		for (ak_lslot *s = registry.heads[registry_slot(key, registry.cap)]; s; s = s->rnext) {
			if (s->key != key || !s->eff || (given && !slot_matches(s, kinds, args, n))) continue;
			ak_loader *l = s->l;
			// Once per loader: its landing answers it, whichever of its
			// calls were reached.
			bool waiting = false;
			for (uint32_t i = 0; i < l->waits.len && !waiting; i++) waiting = l->waits.data[i].w == w;
			if (!waiting) {
				w->rc++;
				w->left++;
				ak_vec_push(&l->waits, ((loader_wait){w, l->runs + 1}));
			}
			ak_signal_write(&s->again);
		}
	}
	ak_batch_end();
	wait_done(w);
	return (ak_val){.p = f};
}

uint32_t ak_ui_load_registered(void) { return registry.n; }
