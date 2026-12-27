---
title: "Package time"
description: "Package time. A Duration is a count of nanoseconds; a Time is an instant and"
---

# Package time

Package time. A Duration is a count of nanoseconds; a Time is an instant and
the location it is shown in.

## Constants

```
const Layout = "01/02 03:04:05PM '06 -0700"
```

the reference time itself

```
const ANSIC = "Mon Jan _2 15:04:05 2006"
```

as C's asctime

```
const UnixDate = "Mon Jan _2 15:04:05 MST 2006"
```

as the date command

```
const RubyDate = "Mon Jan 02 15:04:05 -0700 2006"
```

as Ruby

```
const RFC822 = "02 Jan 06 15:04 MST"
```

RFC 822, zone by name

```
const RFC822Z = "02 Jan 06 15:04 -0700"
```

RFC 822, zone as an offset

```
const RFC850 = "Monday, 02-Jan-06 15:04:05 MST"
```

RFC 850

```
const RFC1123 = "Mon, 02 Jan 2006 15:04:05 MST"
```

RFC 1123, zone by name

```
const RFC1123Z = "Mon, 02 Jan 2006 15:04:05 -0700"
```

RFC 1123, zone as an offset

```
const RFC3339 = "2006-01-02T15:04:05Z07:00"
```

RFC 3339, to the second

```
const RFC3339Nano = "2006-01-02T15:04:05.999999999Z07:00"
```

RFC 3339 with the fraction of a second

```
const Kitchen = "3:04PM"
```

a time of day, 12 hour

```
const Stamp = "Jan _2 15:04:05"
```

a log stamp

```
const StampMilli = "Jan _2 15:04:05.000"
```

a log stamp, milliseconds

```
const StampMicro = "Jan _2 15:04:05.000000"
```

a log stamp, microseconds

```
const StampNano = "Jan _2 15:04:05.000000000"
```

a log stamp, nanoseconds

```
const DateTime = "2006-01-02 15:04:05"
```

date and time

```
const DateOnly = "2006-01-02"
```

a date

```
const TimeOnly = "15:04:05"
```

a time of day

```
const Nanosecond Duration = 1
```

Nanosecond is the unit of Duration.

```
const Microsecond Duration = 1000
```

Microsecond is a thousand nanoseconds.

```
const Millisecond Duration = 1000000
```

Millisecond is a thousand microseconds.

```
const Second Duration = 1000000000
```

Second is a thousand milliseconds.

```
const Minute Duration = 60000000000
```

Minute is sixty seconds.

```
const Hour Duration = 3600000000000
```

Hour is sixty minutes.

```
const UTC Location = 0
```

offset zero

```
const Local Location = 1
```

the zone of the machine

```
const January Month = iota + 1
```

month 1

```
const (
	February Month = iota + 1
)
```

month 2

```
const (
	March Month = iota + 1
)
```

month 3

```
const (
	April Month = iota + 1
)
```

month 4

```
const (
	May Month = iota + 1
)
```

month 5

```
const (
	June Month = iota + 1
)
```

month 6

```
const (
	July Month = iota + 1
)
```

month 7

```
const (
	August Month = iota + 1
)
```

month 8

```
const (
	September Month = iota + 1
)
```

month 9

```
const (
	October Month = iota + 1
)
```

month 10

```
const (
	November Month = iota + 1
)
```

month 11

```
const (
	December Month = iota + 1
)
```

month 12

```
const Sunday Weekday = iota
```

day 0 of the week

```
const (
	Monday Weekday = iota
)
```

day 1 of the week

```
const (
	Tuesday Weekday = iota
)
```

day 2 of the week

```
const (
	Wednesday Weekday = iota
)
```

day 3 of the week

```
const (
	Thursday Weekday = iota
)
```

day 4 of the week

```
const (
	Friday Weekday = iota
)
```

day 5 of the week

```
const (
	Saturday Weekday = iota
)
```

day 6 of the week

## Functions

```
func After(d Duration) chan Time
```

After returns a channel that yields the time once, after d. It costs one
allocation and no task.

Uses: clock

```
func Date(year int, month Month, day int, hour int, min int, sec int, nsec int, loc Location) Time
```

Date is the time with these fields in loc. Values out of range carry over, as
in Go: 32 October is 1 November.

```
func FixedZone(name string, offset int) Location
```

FixedZone is a zone offset seconds east of UTC. The name isn't kept: such a
zone prints as its offset.

```
func NewTicker(d Duration) Ticker
```

NewTicker is a Ticker with the period d. It panics if d <= 0.

Uses: clock

```
func Now() Time
```

Now is the current time.

Uses: clock

```
func Parse(layout string, value string) Result[Time]
```

Parse reads a time written in a layout. Without a zone in the layout the
time is UTC.

```
func ParseDuration(s string) Result[Duration]
```

ParseDuration reads "300ms", "-1.5h" or "2h45m".

```
func ParseInLocation(layout string, value string, loc Location) Result[Time]
```

ParseInLocation is Parse with loc as the zone of a value that names none.

```
func Since(t Time) Duration
```

Since is the time passed since t.

Uses: clock

```
func Sleep(d Duration)
```

Sleep blocks the task for d; not at all if d <= 0.

```
func Tick(d Duration) chan Time
```

Tick is a ticker's channel, for a loop that never stops it.

Uses: clock

```
func Unix(sec int, nsec int) Time
```

Unix is the local time sec seconds and nsec nanoseconds after 1970.

```
func UnixMicro(us int) Time
```

UnixMicro is the local time us microseconds after 1970.

```
func UnixMilli(ms int) Time
```

UnixMilli is the local time ms milliseconds after 1970.

```
func Until(t Time) Duration
```

Until is the time left until t.

Uses: clock

```
func WithTimeout[T any](d Duration, f func() T) Result[T]
```

WithTimeout runs f in a task. If d passes first, f is cancelled (its blocking
calls return early and cancelled() is true) and the result is an error, once f
has returned.

Uses: nothing

## Types

### Duration

```
type Duration int
```

Duration is a length of time in nanoseconds.

```
func (d Duration) Abs() Duration
```

Abs is d without its sign; the most negative Duration gives the largest.

```
func (d Duration) Hours() float64
```

Hours is d in hours, with the fraction.

```
func (d Duration) Microseconds() int
```

Microseconds is d in whole microseconds, rounded toward zero.

```
func (d Duration) Milliseconds() int
```

Milliseconds is d in whole milliseconds, rounded toward zero.

```
func (d Duration) Minutes() float64
```

Minutes is d in minutes, with the fraction.

```
func (d Duration) Nanoseconds() int
```

Nanoseconds is d as a count of nanoseconds.

```
func (d Duration) Round(m Duration) Duration
```

Round rounds to the nearest multiple of m, halfway away from zero.

```
func (d Duration) Seconds() float64
```

Seconds is d in seconds, with the fraction.

```
func (d Duration) String() string
```

String prints a Duration as Go does: 1.5s, 2m3s, 450ms.

```
func (d Duration) Truncate(m Duration) Duration
```

Truncate rounds d toward zero to a multiple of m; d itself if m <= 0.

### Location

```
type Location int
```

Location says which clock a Time is read on: UTC, Local or a fixed zone.

### Month

```
type Month int
```

Month is a month of the year, January being 1.

```
func (m Month) String() string
```

String is the English name of the month.

### Ticker

```
type Ticker struct {
	C chan Time
}
```

A Ticker yields the time on C every period. Ticks nobody takes are dropped.

```
func (t Ticker) Stop()
```

Stop ends the ticks. It does not close C.

### Time

```
type Time struct { /* unexported fields */ }
```

Time is a moment, as read by Now.

```
func (t Time) Add(d Duration) Time
```

Add is t moved by d.

```
func (t Time) AddDate(years int, months int, days int) Time
```

AddDate adds calendar years, months and days.

```
func (t Time) After(u Time) bool
```

After reports whether t is later than u.

```
func (t Time) Before(u Time) bool
```

Before reports whether t is earlier than u.

```
func (t Time) Clock() (int, int, int)
```

Clock is the hour, minute and second.

```
func (t Time) Compare(u Time) int
```

Compare is -1, 0 or 1 as t is before, the same instant as, or after u.

```
func (t Time) Date() (int, Month, int)
```

Date is the year, month and day.

```
func (t Time) Day() int
```

Day is the day of the month.

```
func (t Time) Equal(u Time) bool
```

Equal reports whether t and u are the same instant, in whatever zones.

```
func (t Time) Format(layout string) string
```

Format writes the time in a layout such as "2006-01-02 15:04:05".

```
func (t Time) Hour() int
```

Hour is the hour, 0 to 23.

```
func (t Time) In(loc Location) Time
```

In is the same moment read in loc.

```
func (t Time) IsZero() bool
```

IsZero reports whether t is the zero Time: 1 January of year 1, 00:00 UTC.

```
func (t Time) Local() Time
```

Local is the same moment read in the local zone.

```
func (t Time) Location() Location
```

Location is the zone t is read in.

```
func (t Time) MarshalJSON() string
```

MarshalJSON and UnmarshalJSON give a Time the RFC 3339 form Go gives it.

```
func (t Time) Minute() int
```

Minute is the minute, 0 to 59.

```
func (t Time) Month() Month
```

Month is the month of t in its zone.

```
func (t Time) Nanosecond() int
```

Nanosecond is the part of the second, in nanoseconds.

```
func (t Time) Round(d Duration) Time
```

Round rounds to the nearest multiple of d, halfway values up.

```
func (t Time) Second() int
```

Second is the second, 0 to 59.

```
func (t Time) String() string
```

String is Go's form: 2006-01-02 15:04:05.999999999 -0700 MST.

```
func (t Time) Sub(u Time) Duration
```

Sub is t - u, from the monotonic clock when both have a reading of it. It
stops at the largest and smallest Duration.

```
func (t Time) Truncate(d Duration) Time
```

Truncate rounds down to a multiple of d since year 1.

```
func (t Time) UTC() Time
```

UTC is the same moment read in UTC.

```
func (t Time) Unix() int
```

Unix is t in seconds since 1970 UTC.

```
func (t Time) UnixMicro() int
```

UnixMicro is t in microseconds since 1970 UTC.

```
func (t Time) UnixMilli() int
```

UnixMilli is t in milliseconds since 1970 UTC.

```
func (t Time) UnixNano() int
```

UnixNano is t in nanoseconds since 1970 UTC.

```
func (t mut Time) UnmarshalJSON(data string) Result[void]
```

UnmarshalJSON sets t from a quoted RFC 3339 string; null leaves it as it
is. Anything else is Err.

```
func (t Time) Weekday() Weekday
```

Weekday is the day of the week.

```
func (t Time) Year() int
```

Year is the year of t in its zone.

```
func (t Time) YearDay() int
```

YearDay is the day of the year, from 1.

```
func (t Time) Zone() (string, int)
```

Zone is the abbreviation of the zone in effect and its offset in seconds east
of UTC.

### TimedOut

```
type TimedOut struct {
	After Duration
}
```

TimedOut is the error of WithTimeout.

```
func (t TimedOut) Error() string
```

Error is the text of the error.

```
func (t TimedOut) Kind() errors.Kind
```

Kind says what sort of failure it is, for errors.Is.

### Weekday

```
type Weekday int
```

Weekday is a day of the week, Sunday being 0.

```
func (d Weekday) String() string
```

String is the English name of the day.
