package runner

func All[T interface{ Run(int) }](t T, n int) { t.Run(n) }
