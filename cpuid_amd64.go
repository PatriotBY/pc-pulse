package main

// cpuid1ecx returns the feature flags of CPUID leaf 1. Bit 31 is set when
// Windows runs on top of a hypervisor.
func cpuid1ecx() uint32
