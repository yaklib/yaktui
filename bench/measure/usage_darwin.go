package main

/*
#include <libproc.h>
#include <mach/mach_time.h>
#include <sys/resource.h>

static int usage(int pid, struct rusage_info_v6 *u) {
	return proc_pid_rusage(pid, RUSAGE_INFO_V6, (rusage_info_t *)u);
}
static double tick_ns(void) {
	mach_timebase_info_data_t t;
	mach_timebase_info(&t);
	return (double)t.numer / t.denom;
}
*/
import "C"

import "fmt"

type usage struct{ cpuMS, wakeups, instrM, energyMJ, rssMB float64 }

func usageOf(pid int) (usage, error) {
	var u C.struct_rusage_info_v6
	if r, err := C.usage(C.int(pid), &u); r != 0 {
		return usage{}, fmt.Errorf("proc_pid_rusage: %w", err)
	}
	return usage{
		cpuMS:    float64(u.ri_user_time+u.ri_system_time) * float64(C.tick_ns()) / 1e6,
		wakeups:  float64(u.ri_pkg_idle_wkups + u.ri_interrupt_wkups),
		instrM:   float64(u.ri_instructions) / 1e6,
		energyMJ: float64(u.ri_energy_nj) / 1e6,
		rssMB:    float64(u.ri_phys_footprint) / (1 << 20),
	}, nil
}

func (u usage) sub(o usage) usage {
	return usage{u.cpuMS - o.cpuMS, u.wakeups - o.wakeups, u.instrM - o.instrM, u.energyMJ - o.energyMJ, u.rssMB}
}
