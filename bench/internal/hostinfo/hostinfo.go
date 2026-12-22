// Package hostinfo captures the machine state that benchmark raw data must
// carry (audit PERF-007): CPU, kernel, governor, turbo, frequency, load,
// throttle counters, memory and swap activity.
package hostinfo

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// FS reads the host's /proc and /sys below Root ("" for the real ones).
type FS struct{ Root string }

func (f FS) read(path string) string {
	b, err := os.ReadFile(filepath.Join(f.Root+"/", path))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Static is what does not change during a session.
type Static struct {
	CPUModel string `json:"cpu_model"`
	NumCPU   int    `json:"num_cpu"`
	Kernel   string `json:"kernel"`
	MemTotal string `json:"mem_total"`
	BootID   string `json:"boot_id"`
}

// State is the changing machine state, sampled around a measurement.
type State struct {
	Load1    float64           `json:"load1"`
	Load     string            `json:"loadavg"`
	Governor map[string]string `json:"governor"`
	Turbo    string            `json:"turbo"` // "disabled", "enabled" or "unknown"
	FreqKHz  map[string]string `json:"freq_khz"`
	// Throttle sums the core and package thermal throttle counts of the
	// sampled CPUs; -1 when the machine exposes none.
	Throttle int64 `json:"thermal_throttle_count"`
	// SwapPages is pswpin+pswpout since boot.
	SwapPages int64 `json:"swap_pages"`
	// ACPower is "online", "offline" or "no_mains_supply" (a desktop).
	ACPower string `json:"ac_power"`
}

// Static reads the unchanging facts.
func (f FS) Static() Static {
	s := Static{Kernel: f.read("proc/sys/kernel/osrelease"), BootID: f.read("proc/sys/kernel/random/boot_id")}
	for _, l := range strings.Split(f.read("proc/cpuinfo"), "\n") {
		k, v, _ := strings.Cut(l, ":")
		switch strings.TrimSpace(k) {
		case "model name":
			s.CPUModel = strings.TrimSpace(v)
		case "processor":
			s.NumCPU++
		}
	}
	for _, l := range strings.Split(f.read("proc/meminfo"), "\n") {
		if v, ok := strings.CutPrefix(l, "MemTotal:"); ok {
			s.MemTotal = strings.TrimSpace(v)
		}
	}
	return s
}

// State samples the given CPUs.
func (f FS) State(cpus []int) State {
	s := State{Load: f.read("proc/loadavg"), Governor: map[string]string{}, FreqKHz: map[string]string{}, Turbo: "unknown", Throttle: -1, ACPower: "no_mains_supply"}
	if fields := strings.Fields(s.Load); len(fields) > 0 {
		s.Load1, _ = strconv.ParseFloat(fields[0], 64)
	}
	for _, c := range cpus {
		dir := "sys/devices/system/cpu/cpu" + strconv.Itoa(c)
		name := strconv.Itoa(c)
		s.Governor[name] = f.read(dir + "/cpufreq/scaling_governor")
		s.FreqKHz[name] = f.read(dir + "/cpufreq/scaling_cur_freq")
		for _, counter := range []string{"/thermal_throttle/core_throttle_count", "/thermal_throttle/package_throttle_count"} {
			if n, err := strconv.ParseInt(f.read(dir+counter), 10, 64); err == nil {
				s.Throttle = max(s.Throttle, 0) + n
			}
		}
	}
	switch noTurbo, boost := f.read("sys/devices/system/cpu/intel_pstate/no_turbo"), f.read("sys/devices/system/cpu/cpufreq/boost"); {
	case noTurbo == "1" || boost == "0":
		s.Turbo = "disabled"
	case noTurbo == "0" || boost == "1":
		s.Turbo = "enabled"
	}
	for _, l := range strings.Split(f.read("proc/vmstat"), "\n") {
		k, v, _ := strings.Cut(l, " ")
		if k == "pswpin" || k == "pswpout" {
			n, _ := strconv.ParseInt(v, 10, 64)
			s.SwapPages += n
		}
	}
	supplies, _ := filepath.Glob(f.Root + "/sys/class/power_supply/*")
	for _, dir := range supplies {
		rel := strings.TrimPrefix(dir, f.Root+"/")
		if f.read(rel+"/type") != "Mains" {
			continue
		}
		if f.read(rel+"/online") == "1" {
			s.ACPower = "online"
			break
		}
		s.ACPower = "offline"
	}
	return s
}

// CPUTimes returns the busy and total jiffies of all CPUs from /proc/stat.
func (f FS) CPUTimes() (busy, total uint64) {
	line, _, _ := strings.Cut(f.read("proc/stat"), "\n")
	fields := strings.Fields(line)
	// user nice system idle iowait irq softirq steal; guest time is
	// already inside user.
	for i := 1; i < len(fields) && i <= 8; i++ {
		n, _ := strconv.ParseUint(fields[i], 10, 64)
		total += n
		if i != 4 && i != 5 {
			busy += n
		}
	}
	return busy, total
}

// PhysicalCores picks the first logical CPU of each physical core, in order.
func (f FS) PhysicalCores() []int {
	dirs, _ := filepath.Glob(f.Root + "/sys/devices/system/cpu/cpu[0-9]*")
	var ids []int
	for _, d := range dirs {
		if n, err := strconv.Atoi(strings.TrimPrefix(filepath.Base(d), "cpu")); err == nil {
			ids = append(ids, n)
		}
	}
	sort.Ints(ids)
	seen := map[string]bool{}
	var out []int
	for _, n := range ids {
		if key := f.CoreKey(n); key != "" && !seen[key] {
			seen[key] = true
			out = append(out, n)
		}
	}
	return out
}

// CoreKey identifies the physical core of a logical CPU, "" if unknown.
func (f FS) CoreKey(cpu int) string {
	dir := "sys/devices/system/cpu/cpu" + strconv.Itoa(cpu) + "/topology/"
	core := f.read(dir + "core_id")
	if core == "" {
		return ""
	}
	return f.read(dir+"physical_package_id") + ":" + core
}
