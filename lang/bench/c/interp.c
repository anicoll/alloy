#include <stdio.h>
#include <stdlib.h>

enum { PUSH, LOAD, STORE, ADD, SUB, MUL, LESS, JUMP_IF_NOT, JUMP, HALT };
typedef struct { unsigned char op; long arg; } Op;

static long run(const Op *code, long limit) {
    long *stack = calloc(64, sizeof *stack), *vars = calloc(8, sizeof *vars);
    long sp = 0, pc = 0;
    vars[2] = limit;
    for (;;) {
        Op op = code[pc++];
        switch (op.op) {
        case PUSH: stack[sp++] = op.arg; break;
        case LOAD: stack[sp++] = vars[op.arg]; break;
        case STORE: vars[op.arg] = stack[--sp]; break;
        case ADD: sp--; stack[sp - 1] += stack[sp]; break;
        case SUB: sp--; stack[sp - 1] -= stack[sp]; break;
        case MUL: sp--; stack[sp - 1] *= stack[sp]; break;
        case LESS: sp--; stack[sp - 1] = stack[sp - 1] < stack[sp]; break;
        case JUMP_IF_NOT:
            if (!stack[--sp]) pc = op.arg;
            break;
        case JUMP: pc = op.arg; break;
        case HALT: {
            long r = vars[0];
            free(stack), free(vars);
            return r;
        }
        }
    }
}

int main(void) {
    Op init[] = {
        {PUSH, 0}, {STORE, 0}, {PUSH, 0}, {STORE, 1},
        {LOAD, 1}, {LOAD, 2}, {LESS}, {JUMP_IF_NOT, 19},
        {LOAD, 0}, {PUSH, 3}, {MUL}, {LOAD, 1}, {ADD}, {PUSH, 1}, {SUB}, {STORE, 0},
        {LOAD, 1}, {PUSH, 1}, {JUMP, 20},
        {HALT},
        {ADD}, {STORE, 1}, {JUMP, 4},
    };
    long n = sizeof init / sizeof *init;
    Op *code = malloc(sizeof init);
    for (long i = 0; i < n; i++) code[i] = init[i];
    printf("%ld\n", run(code, 10000000));
    free(code);
    return 0;
}
