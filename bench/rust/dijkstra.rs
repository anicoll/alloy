struct Edge {
    to: usize,
    cost: i64,
}

#[derive(Clone, Copy)]
struct Item {
    dist: i64,
    node: usize,
}

struct Heap {
    items: Vec<Item>,
}

impl Heap {
    fn push(&mut self, x: Item) {
        self.items.push(x);
        let mut i = self.items.len() - 1;
        while i > 0 {
            let up = (i - 1) / 2;
            if self.items[up].dist <= self.items[i].dist {
                break;
            }
            self.items.swap(up, i);
            i = up;
        }
    }

    fn pop(&mut self) -> Option<Item> {
        let top = *self.items.first()?;
        let last = self.items.pop()?;
        if self.items.is_empty() {
            return Some(top);
        }
        self.items[0] = last;
        let mut i = 0;
        loop {
            let mut kid = 2 * i + 1;
            if kid >= self.items.len() {
                break;
            }
            if kid + 1 < self.items.len() && self.items[kid + 1].dist < self.items[kid].dist {
                kid += 1;
            }
            if self.items[i].dist <= self.items[kid].dist {
                break;
            }
            self.items.swap(i, kid);
            i = kid;
        }
        Some(top)
    }
}

fn shortest(graph: &[Vec<Edge>], from: usize) -> Vec<i64> {
    let mut dist = vec![1i64 << 60; graph.len()];
    dist[from] = 0;
    let mut h = Heap { items: Vec::new() };
    h.push(Item { dist: 0, node: from });
    while let Some(it) = h.pop() {
        if it.dist > dist[it.node] {
            continue;
        }
        for e in &graph[it.node] {
            let d = it.dist + e.cost;
            if d < dist[e.to] {
                dist[e.to] = d;
                h.push(Item { dist: d, node: e.to });
            }
        }
    }
    dist
}

fn main() {
    let n: i64 = 50000;
    let mut graph: Vec<Vec<Edge>> = (0..n).map(|_| Vec::new()).collect();
    let mut x: i64 = 1;
    for _ in 0..n * 5 {
        x = (x * 1103515245 + 12345) % 2147483648;
        let a = x >> 8;
        x = (x * 1103515245 + 12345) % 2147483648;
        let b = x >> 8;
        graph[(a % n) as usize].push(Edge { to: (b % n) as usize, cost: 1 + a % 97 });
    }
    let mut sum = 0;
    for s in 0..10 {
        for d in shortest(&graph, s * 37) {
            if d < 1 << 60 {
                sum += d;
            }
        }
    }
    println!("{}", sum);
}
