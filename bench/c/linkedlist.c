#include <stdio.h>
#include <stdlib.h>

typedef struct Node {
    long value;
    struct Node *next;
} Node;

static long sum(const Node *at) {
    long total = 0;
    for (; at; at = at->next) total += at->value;
    return total;
}

int main(void) {
    long total = 0;
    for (long r = 0; r < 20; r++) {
        Node *head = NULL;
        for (long i = 0; i < 100000; i++) {
            Node *n = malloc(sizeof *n);
            n->value = i ^ r;
            n->next = head;
            head = n;
        }
        for (int k = 0; k < 20; k++) total += sum(head);
        while (head) {
            Node *next = head->next;
            free(head);
            head = next;
        }
    }
    printf("%ld\n", total);
    return 0;
}
