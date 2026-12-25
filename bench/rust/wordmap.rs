use std::collections::HashMap;

fn main() {
    let vocab: Vec<String> = (0..50000i64).map(|i| format!("word-{}", i * 7919 % 100003)).collect();
    let mut counts: HashMap<String, i64> = HashMap::new();
    let mut x: i64 = 12345;
    for _ in 0..5000000 {
        x = (x * 1103515245 + 12345) % 2147483648;
        let r = x >> 8;
        let k = if r & 1 == 0 { r % 500 } else { r % 50000 };
        let w = &vocab[k as usize];
        // entry() would need an owned key every time.
        if let Some(n) = counts.get_mut(w) {
            *n += 1;
        } else {
            counts.insert(w.clone(), 1);
        }
    }
    let (mut best, mut total) = (0, 0);
    for w in &vocab {
        if let Some(&n) = counts.get(w) {
            total += n;
            best = best.max(n);
        }
    }
    println!("{} {} {}", counts.len(), total, best);
}
