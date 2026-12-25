---
title: Values that move
date: 2024-03-05
tags: alloy, memory
---
# Values that move

After `b := a` the name `a` is gone:

```go
b := a
fmt.Println(a) // error
```

1. A string moves.
2. A number is copied:
   - `int`
   - `float64`
