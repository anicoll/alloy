#include <stdio.h>
#include <stdlib.h>
#include <string.h>

enum { T_NUM, T_NAME, T_OP, T_END };
typedef struct { int kind; char *text; long value; } Token;
typedef struct { Token *v; int n, cap, pos; } Tokens;

typedef struct Expr { int kind; char op; long value; char *name; struct Expr *a, *b; } Expr;
enum { E_LIT, E_VAR, E_BIN, E_NEG };

static char *copy(const char *s, int n) {
    char *p = malloc(n + 1);
    memcpy(p, s, n);
    p[n] = 0;
    return p;
}

static void push(Tokens *t, Token x) {
    if (t->n == t->cap) t->v = realloc(t->v, (t->cap = t->cap ? t->cap * 2 : 8) * sizeof *t->v);
    t->v[t->n++] = x;
}

static int tokenize(const char *s, Tokens *t) {
    int i = 0;
    while (s[i]) {
        char c = s[i];
        int start = i;
        if (c == ' ') i++;
        else if (c >= '0' && c <= '9') {
            long v = 0;
            while (s[i] >= '0' && s[i] <= '9') v = v * 10 + (s[i++] - '0');
            push(t, (Token){T_NUM, copy(s + start, i - start), v});
        } else if (c >= 'a' && c <= 'z') {
            while (s[i] >= 'a' && s[i] <= 'z') i++;
            push(t, (Token){T_NAME, copy(s + start, i - start), 0});
        } else if (strchr("+-*/()", c)) {
            push(t, (Token){T_OP, copy(s + i, 1), 0});
            i++;
        } else return 1;
    }
    push(t, (Token){T_END, copy("", 0), 0});
    return 0;
}

static Expr *node(int kind, char op, Expr *a, Expr *b) {
    Expr *e = calloc(1, sizeof *e);
    e->kind = kind, e->op = op, e->a = a, e->b = b;
    return e;
}

static void release(Expr *e) {
    if (!e) return;
    release(e->a);
    release(e->b);
    free(e->name);
    free(e);
}

static int is_op(Tokens *t, char op) { return t->v[t->pos].kind == T_OP && t->v[t->pos].text[0] == op; }
static Expr *sum(Tokens *t);

static Expr *unary(Tokens *t) {
    if (is_op(t, '-')) {
        t->pos++;
        Expr *x = unary(t);
        return x ? node(E_NEG, 0, x, NULL) : NULL;
    }
    if (is_op(t, '(')) {
        t->pos++;
        Expr *e = sum(t);
        if (!e) return NULL;
        if (!is_op(t, ')')) {
            release(e);
            return NULL;
        }
        t->pos++;
        return e;
    }
    Token *k = &t->v[t->pos++];
    if (k->kind == T_NUM) {
        Expr *e = node(E_LIT, 0, NULL, NULL);
        e->value = k->value;
        return e;
    }
    if (k->kind == T_NAME) {
        Expr *e = node(E_VAR, 0, NULL, NULL);
        e->name = strdup(k->text);
        return e;
    }
    return NULL;
}

static Expr *chain(Tokens *t, Expr *(*next)(Tokens *), char p, char q) {
    Expr *left = next(t);
    while (left && (is_op(t, p) || is_op(t, q))) {
        char op = t->v[t->pos++].text[0];
        Expr *right = next(t);
        if (!right) {
            release(left);
            return NULL;
        }
        left = node(E_BIN, op, left, right);
    }
    return left;
}
static Expr *product(Tokens *t) { return chain(t, unary, '*', '/'); }
static Expr *sum(Tokens *t) { return chain(t, product, '+', '-'); }

typedef struct { const char *name; long value; } Var;
static const Var vars[] = {{"width", 12}, {"height", 7}, {"x", 3}, {"count", 1000}};

static int eval(Expr *e, long *out) {
    long x, y;
    switch (e->kind) {
    case E_LIT: *out = e->value; return 0;
    case E_VAR:
        for (int i = 0; i < 4; i++)
            if (!strcmp(vars[i].name, e->name)) return *out = vars[i].value, 0;
        return 1;
    case E_NEG:
        if (eval(e->a, &x)) return 1;
        *out = -x;
        return 0;
    }
    if (eval(e->a, &x) || eval(e->b, &y)) return 1;
    switch (e->op) {
    case '+': *out = x + y; return 0;
    case '-': *out = x - y; return 0;
    case '*': *out = x * y; return 0;
    }
    if (y == 0) return 1;
    *out = x / y;
    return 0;
}

static int run(const char *src, long *out) {
    Tokens t = {0};
    int err = tokenize(src, &t);
    if (!err) {
        Expr *e = sum(&t);
        err = e ? eval(e, out) : 1;
        release(e);
    }
    for (int i = 0; i < t.n; i++) free(t.v[i].text);
    free(t.v);
    return err;
}

int main(void) {
    long total = 0, errors = 0;
    for (int i = 0; i < 200000; i++) {
        char src[128];
        int n = i % 1000;
        if (i % 100 != 0) snprintf(src, sizeof src, "(%d + width) * height - x * (count - %d) / (x + %d) + -(x * x - 5)", n, n, n);
        else snprintf(src, sizeof src, "(%d + width) * height - x * (count - %d) / (x + %d %% 7)", n, n, n);
        long v;
        if (run(src, &v)) errors++;
        else total += v;
    }
    printf("%ld %ld\n", total, errors);
    return 0;
}
