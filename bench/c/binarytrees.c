#include <stdio.h>
#include <stdlib.h>

typedef struct Node { struct Node *left, *right; } Node;

static Node *build(int depth) {
    Node *n = malloc(sizeof *n);
    n->left = depth ? build(depth - 1) : NULL;
    n->right = depth ? build(depth - 1) : NULL;
    return n;
}

static int check(const Node *n) {
    int total = 1;
    if (n->left) total += check(n->left);
    if (n->right) total += check(n->right);
    return total;
}

static void destroy(Node *n) {
    if (n->left) destroy(n->left);
    if (n->right) destroy(n->right);
    free(n);
}

int main(void) {
    int max_depth = 18;
    Node *long_lived = build(max_depth);
    for (int d = 4; d <= max_depth; d += 2) {
        int iters = 1 << (max_depth - d + 4);
        long sum = 0;
        for (int i = 0; i < iters; i++) {
            Node *t = build(d);
            sum += check(t);
            destroy(t);
        }
        printf("%d trees of depth %d check: %ld\n", iters, d, sum);
    }
    printf("long lived tree of depth %d check: %d\n", max_depth, check(long_lived));
    destroy(long_lived);
    return 0;
}
