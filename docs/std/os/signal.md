---
title: "Package os/signal"
description: "Package signal receives operating system signals on channels."
---

# Package os/signal

Package signal receives operating system signals on channels.


```go
stop := signal.Notify(os.Interrupt, os.SIGTERM)
select {
case <-stop:
	...
}
```

## Functions

```
func Ignore(sigs ...os.Signal)
```

Ignore makes these signals have no effect on the program.

Uses: process

```
func Notify(sigs ...os.Signal) chan os.Signal
```

Notify returns a channel that receives these signals, which no longer end the
program. With several channels for one signal, one of them gets it.

Uses: process

```
func Reset(sigs ...os.Signal)
```

Reset gives the signals their usual effect again.

Uses: process
