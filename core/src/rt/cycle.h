// cycle.h: what a component's or a store's env still holds itself
// through once its owner is gone, let go of (cycle.c).
#ifndef AK_RT_CYCLE_H
#define AK_RT_CYCLE_H

#include "rt/rt.h"

// ak_env_made: a component or store whose env, which box will hold, may
// come to hold itself (lang/ir's holdsItself) is being made: as the
// current owner goes, its env is let go of, or queued for ak_cycles_run
// when something still holds it or its states. Called before its members
// are made, so that it runs after their cleanups.
void ak_env_made(ak_box *box);
// ak_env_whole: env is whole, and its owner holds it: until that goes
// what it holds is live, and isn't looked into.
void ak_env_whole(void *env);

// ak_cycles_run lets go of the current loop's queued envs that nothing
// but themselves holds. all: those found held before, too, which wait
// longer each time otherwise.
void ak_cycles_run(bool all);
// ak_cycles_end runs them all a last time, as the loop ends, and lets go
// of the queue.
void ak_cycles_end(void);

// ak_cycle_release releases p, breaking the cycles through it when
// nothing else holds them (a worker's env, as its thread ends).
void ak_cycle_release(void *p);

// A runtime object's (ak_opaque) references, each called for each one it
// has counted, and a cell's value let go of: the VM's (vm/react.c). One
// it doesn't know has none: what it holds counts as held from outside.
typedef void (*ak_cycle_each)(void *ctx, void *ref);
extern void (*ak_cycle_refs)(const ak_obj *o, ak_cycle_each each, void *ctx);
extern void (*ak_cycle_clear)(ak_obj *o);
// Whether an env's member is a state of its own, which no other env has
// as a member: a cell, or the model of a prop it assigns.
extern bool (*ak_cycle_own)(const ak_obj *o);

#endif
