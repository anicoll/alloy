fn table(n: usize, m: usize) -> Vec<Vec<i64>> {
    vec![vec![0; m]; n]
}

fn distance(a: &[u8], b: &[u8]) -> i64 {
    let mut d = table(a.len() + 1, b.len() + 1);
    for i in 0..=a.len() {
        d[i][0] = i as i64;
    }
    for j in 0..=b.len() {
        d[0][j] = j as i64;
    }
    for i in 1..=a.len() {
        for j in 1..=b.len() {
            let cost = if a[i - 1] == b[j - 1] { 0 } else { 1 };
            d[i][j] = (d[i - 1][j] + 1).min(d[i][j - 1] + 1).min(d[i - 1][j - 1] + cost);
        }
    }
    d[a.len()][b.len()]
}

fn common(a: &[u8], b: &[u8]) -> i64 {
    let mut t = table(a.len() + 1, b.len() + 1);
    for i in 0..a.len() {
        for j in 0..b.len() {
            t[i + 1][j + 1] = if a[i] == b[j] { t[i][j] + 1 } else { t[i][j + 1].max(t[i + 1][j]) };
        }
    }
    t[a.len()][b.len()]
}

fn knapsack(weights: &[usize], values: &[i64], room: usize) -> i64 {
    let mut best = table(weights.len() + 1, room + 1);
    for i in 1..=weights.len() {
        for w in 0..=room {
            best[i][w] = best[i - 1][w];
            if weights[i - 1] <= w {
                best[i][w] = best[i][w].max(best[i - 1][w - weights[i - 1]] + values[i - 1]);
            }
        }
    }
    best[weights.len()][room]
}

fn next(x: &mut i64) -> i64 {
    *x = (*x * 1103515245 + 12345) % 2147483648;
    *x
}

fn text(n: usize, seed: i64) -> Vec<u8> {
    let mut x = seed;
    (0..n).map(|_| 97 + ((next(&mut x) >> 12) % 6) as u8).collect()
}

fn main() {
    let a = text(3000, 1);
    let b = text(3000, 2);
    let mut total = 0;
    for r in 0..4 {
        total += distance(&a[r..], &b) * 100000 + common(&a, &b[r..]);
    }
    let (mut weights, mut values) = (Vec::new(), Vec::new());
    let mut x = 3;
    for _ in 0..300 {
        next(&mut x);
        weights.push((5 + (x >> 8) % 60) as usize);
        values.push(10 + (x >> 16) % 90);
    }
    println!("{} {}", total, knapsack(&weights, &values, 20000));
}
