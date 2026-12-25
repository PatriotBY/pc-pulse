package main

import (
	"encoding/binary"
	"sort"
	"strconv"
	"strings"
)

func clamp(v, lo, hi float64) float64 {
	if !(v > lo) { // also catches NaN
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// parseGPUInstance splits a counter instance such as
// "pid_1234_luid_0x00000000_0x0000C5B6_phys_0_eng_3_engtype_VideoDecode".
// Memory counters have no pid and no engine part.
func parseGPUInstance(s string) (luid, eng, engType string, ok bool) {
	i := strings.Index(s, "luid_")
	if i < 0 {
		return
	}
	p := strings.SplitN(s[i:], "_", 10)
	if len(p) < 5 {
		return
	}
	luid = strings.ToLower(p[1] + "_" + p[2])
	if len(p) >= 7 && p[5] == "eng" {
		eng = p[4] + "_" + p[6]
		if j := strings.Index(s, "engtype_"); j >= 0 {
			engType = s[j+len("engtype_"):]
		}
	}
	return luid, eng, engType, true
}

type gpuLoad struct {
	util    float64
	engines []Engine
}

// gpuLoads adds up all processes per engine. Like Task Manager, the adapter's
// load is that of its busiest engine, not the sum.
func gpuLoads(items map[string]float64) map[string]gpuLoad {
	type key struct{ luid, eng, typ string }
	sum := map[key]float64{}
	for inst, v := range items {
		if luid, eng, typ, ok := parseGPUInstance(inst); ok && eng != "" {
			if typ == "" {
				typ = "Engine " + eng
			}
			sum[key{luid, eng, typ}] += v
		}
	}
	byType := map[string]map[string]float64{}
	for k, v := range sum {
		if byType[k.luid] == nil {
			byType[k.luid] = map[string]float64{}
		}
		byType[k.luid][k.typ] = max(byType[k.luid][k.typ], clamp(v, 0, 100))
	}
	out := map[string]gpuLoad{}
	for luid, m := range byType {
		var g gpuLoad
		for n, u := range m {
			g.engines = append(g.engines, Engine{n, u})
			g.util = max(g.util, u)
		}
		sort.Slice(g.engines, func(a, b int) bool {
			ra, rb := engineRank(g.engines[a].Name), engineRank(g.engines[b].Name)
			if ra != rb {
				return ra < rb
			}
			return g.engines[a].Name < g.engines[b].Name
		})
		out[luid] = g
	}
	return out
}

func engineRank(n string) int {
	n = strings.ToLower(strings.ReplaceAll(n, " ", ""))
	for i, p := range []string{"3d", "copy", "videoencode", "videodecode", "videocodec", "videoprocessing", "compute", "cuda"} {
		if strings.HasPrefix(n, p) {
			return i
		}
	}
	return 99
}

// parseDiskInstance splits "0 C: D:" into the drive number and its letters.
func parseDiskInstance(s string) (int, string, bool) {
	num, letters, _ := strings.Cut(s, " ")
	id, err := strconv.Atoi(num)
	return id, strings.TrimSpace(letters), err == nil
}

// perCore turns "group,index" instances into an ordered list.
func perCore(items map[string]float64) (total float64, per []float64) {
	type core struct {
		g, n int
		v    float64
	}
	var cs []core
	for k, v := range items {
		if k == "_Total" {
			total = clamp(v, 0, 100)
			continue
		}
		a, b, _ := strings.Cut(k, ",")
		g, e1 := strconv.Atoi(a)
		n, e2 := strconv.Atoi(b)
		if e1 == nil && e2 == nil {
			cs = append(cs, core{g, n, clamp(v, 0, 100)})
		}
	}
	sort.Slice(cs, func(a, b int) bool {
		if cs[a].g != cs[b].g {
			return cs[a].g < cs[b].g
		}
		return cs[a].n < cs[b].n
	})
	per = make([]float64, len(cs))
	for i, c := range cs {
		per[i] = c.v
	}
	return
}

// parseSMBIOS reads the memory modules (type 17) from a raw SMBIOS table.
func parseSMBIOS(t []byte) (m MemModules) {
	for len(t) >= 4 {
		typ, n := t[0], int(t[1])
		if n < 4 || n > len(t) {
			return
		}
		s := t[:n]
		if typ == 17 && n >= 0x15 {
			m.Slots++
			size := uint64(binary.LittleEndian.Uint16(s[0x0C:]))
			switch {
			case size == 0xFFFF:
				size = 0
			case size == 0x7FFF && n >= 0x20:
				size = uint64(binary.LittleEndian.Uint32(s[0x1C:])&0x7FFFFFFF) << 20
			case size&0x8000 != 0:
				size = (size & 0x7FFF) << 10
			default:
				size <<= 20
			}
			if size > 0 {
				m.SlotsUsed++
				m.Installed += size
				m.Form = map[byte]string{0x09: "DIMM", 0x0D: "SODIMM", 0x0B: "Row of chips", 0x10: "Die"}[s[0x0E]]
				m.Kind = map[byte]string{0x18: "DDR3", 0x1A: "DDR4", 0x1D: "LPDDR3", 0x1E: "LPDDR4", 0x22: "DDR5", 0x23: "LPDDR5"}[s[0x12]]
				speed := 0
				if n >= 0x17 {
					speed = int(binary.LittleEndian.Uint16(s[0x15:]))
				}
				if n >= 0x22 {
					if c := int(binary.LittleEndian.Uint16(s[0x20:])); c > 0 && c < 0xFFFF {
						speed = c
					}
				}
				if speed > 0 && speed < 0xFFFF {
					m.MTs = speed
				}
			}
		}
		// Strings follow the formatted part and end with two zero bytes.
		i := n
		for i+1 < len(t) && (t[i] != 0 || t[i+1] != 0) {
			i++
		}
		if i+2 > len(t) || typ == 127 {
			return
		}
		t = t[i+2:]
	}
	return
}
