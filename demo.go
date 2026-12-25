package main

import (
	"math"
	"math/rand/v2"
	"time"
)

// demo produces invented readings for working on the page without Windows.
type demo struct{ n float64 }

func (d *demo) Collect() Snapshot {
	d.n++
	w := func(period, phase, lo, hi float64) float64 {
		v := .5 + .3*math.Sin(d.n/period+phase) + .2*math.Sin(d.n/period*2.7+phase*3) + .14*(rand.Float64()-.5)
		return lo + clamp(v, 0, 1)*(hi-lo)
	}
	const gb = 1 << 30
	per := make([]float64, 16)
	sum := 0.0
	for i := range per {
		per[i] = w(5+float64(i%5), float64(i)*1.3, 2, 70)
		sum += per[i]
	}
	used := uint64(w(40, 1, 14, 19) * gb)
	burst := clamp(w(4, 0, -60, 100), 0, 100)
	g3d := w(7, 2, 5, 80)
	return Snapshot{
		T: time.Now().UnixMilli(), Host: "DEMO-PC", OS: "Windows 11 Pro (демо)", Uptime: 273840 + int64(d.n),
		CPU: CPU{Name: "Demo CPU 8-Core Processor", Util: sum / 16, Per: per, MHz: w(3, 0, 3600, 4700), BaseMHz: 3800, Sockets: 1, Cores: 8, Logical: 16,
			Procs: 247, Threads: 3890 + rand.IntN(40), Handles: 121480 + rand.IntN(900), Virt: "on", L1: 512 << 10, L2: 4 << 20, L3: 32 << 20},
		Mem: Mem{Total: 32 * gb, Used: used, Avail: 32*gb - used, Modified: gb / 5, Standby: 9 * gb, Committed: used + 6*gb, CommitLimit: 38 * gb, Paged: 700 << 20, NonPaged: 520 << 20,
			MemModules: MemModules{Installed: 32 * gb, MTs: 3600, Kind: "DDR4", Form: "DIMM", SlotsUsed: 2, Slots: 4}},
		Disks: []Disk{
			{ID: 0, Letters: "C:", Model: "Demo NVMe SSD 1TB", Kind: "SSD", Size: 1000204886016, Active: burst, Read: burst * 4.1e6, Write: w(6, 1, 0, 9e7), RespMs: w(5, 0, .1, .9)},
			{ID: 1, Letters: "D:", Model: "Demo HDD 4TB", Kind: "HDD", Size: 4000787030016, Active: w(9, 3, 0, 20), Read: w(9, 3, 0, 9e6), Write: 40000, RespMs: w(5, 2, 4, 11)}},
		Nets: []Net{{ID: "n1", Name: "Ethernet", Desc: "Demo 2.5GbE Controller", Kind: "ethernet", Send: w(4, 1, 2e4, 9e5), Recv: w(6, 0, 1e5, 1.1e7), Link: 1e9, IPv4: "192.168.1.20", IPv6: "fe80::1c2d:3e4f"}},
		GPUs: []GPU{{ID: "g1", Name: "Demo GPU 8GB", Util: g3d, Engines: []Engine{{"3D", g3d}, {"Copy", w(3, 1, 0, 12)}, {"VideoEncode", 0}, {"VideoDecode", w(8, 4, 0, 35)}},
			DedUsed: uint64(w(30, 0, 3, 5) * gb), DedTotal: 8 * gb, ShUsed: gb / 4, ShTotal: 16 * gb, Temp: w(50, 1, 52, 68)}},
	}
}
