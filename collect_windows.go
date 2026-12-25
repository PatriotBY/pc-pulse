package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"net"
	"os"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	pdh      = windows.NewLazySystemDLL("pdh.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	dxgi     = windows.NewLazySystemDLL("dxgi.dll")

	pdhOpenQuery       = pdh.NewProc("PdhOpenQueryW")
	pdhAddCounter      = pdh.NewProc("PdhAddEnglishCounterW")
	pdhCollect         = pdh.NewProc("PdhCollectQueryData")
	pdhGetArray        = pdh.NewProc("PdhGetFormattedCounterArrayW")
	getPerformanceInfo = kernel32.NewProc("K32GetPerformanceInfo")
	globalMemoryStatus = kernel32.NewProc("GlobalMemoryStatusEx")
	getTickCount64     = kernel32.NewProc("GetTickCount64")
	getTopology        = kernel32.NewProc("GetLogicalProcessorInformationEx")
	getFirmwareTable   = kernel32.NewProc("GetSystemFirmwareTable")
	featurePresent     = kernel32.NewProc("IsProcessorFeaturePresent")
	createDXGIFactory1 = dxgi.NewProc("CreateDXGIFactory1")
	kmtOpenFromLuid    = gdi32.NewProc("D3DKMTOpenAdapterFromLuid")
	kmtQueryInfo       = gdi32.NewProc("D3DKMTQueryAdapterInfo")
)

// ---- performance counters ----

type counters struct {
	query windows.Handle
	ids   map[string]uintptr
	buf   []uint64 // uint64 keeps the item array aligned
}

func openCounters(paths ...string) *counters {
	c := &counters{ids: map[string]uintptr{}, buf: make([]uint64, 1<<13)}
	if r, _, _ := pdhOpenQuery.Call(0, 0, uintptr(unsafe.Pointer(&c.query))); r != 0 {
		return c
	}
	for _, p := range paths {
		w, _ := windows.UTF16PtrFromString(p)
		var id uintptr
		if r, _, _ := pdhAddCounter.Call(uintptr(c.query), uintptr(unsafe.Pointer(w)), 0, uintptr(unsafe.Pointer(&id))); r == 0 {
			c.ids[p] = id
		}
	}
	pdhCollect.Call(uintptr(c.query)) // rates need an earlier sample
	return c
}

func (c *counters) collect() { pdhCollect.Call(uintptr(c.query)) }

type counterItem struct {
	name   *uint16
	status uint32
	_      uint32
	value  float64
}

// get returns every instance of a counter. Values of equal names are added.
func (c *counters) get(path string) map[string]float64 {
	id, ok := c.ids[path]
	if !ok {
		return nil
	}
	const (
		fmtDouble  = 0x200
		fmtNoCap   = 0x8000
		pdhMore    = 0x800007D2
		maxCounter = 1 << 26
	)
	for {
		size, n := uint32(len(c.buf)*8), uint32(0)
		r, _, _ := pdhGetArray.Call(id, fmtDouble|fmtNoCap, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&c.buf[0])))
		if uint32(r) == pdhMore && size < maxCounter && int(size) > len(c.buf)*8 {
			c.buf = make([]uint64, size/8+1024)
			continue
		}
		if r != 0 || n == 0 {
			return nil
		}
		out := make(map[string]float64, n)
		for _, it := range unsafe.Slice((*counterItem)(unsafe.Pointer(&c.buf[0])), n) {
			// 0 is valid data, 1 is new data.
			if it.status <= 1 && it.name != nil && !math.IsNaN(it.value) && !math.IsInf(it.value, 0) {
				out[windows.UTF16PtrToString(it.name)] += it.value
			}
		}
		return out
	}
}

func (c *counters) sum(path string) (t float64) {
	for _, v := range c.get(path) {
		t += v
	}
	return
}

const (
	cUtility  = `\Processor Information(*)\% Processor Utility`
	cTime     = `\Processor Information(*)\% Processor Time`
	cPerf     = `\Processor Information(_Total)\% Processor Performance`
	cIdle     = `\PhysicalDisk(*)\% Idle Time`
	cRead     = `\PhysicalDisk(*)\Disk Read Bytes/sec`
	cWrite    = `\PhysicalDisk(*)\Disk Write Bytes/sec`
	cResp     = `\PhysicalDisk(*)\Avg. Disk sec/Transfer`
	cStandby1 = `\Memory\Standby Cache Normal Priority Bytes`
	cStandby2 = `\Memory\Standby Cache Reserve Bytes`
	cStandby3 = `\Memory\Standby Cache Core Bytes`
	cModified = `\Memory\Modified Page List Bytes`
	cEngine   = `\GPU Engine(*)\Utilization Percentage`
	cDed      = `\GPU Adapter Memory(*)\Dedicated Usage`
	cShared   = `\GPU Adapter Memory(*)\Shared Usage`
)

type diskInfo struct {
	model, kind string
	size        uint64
}

type netPrev struct {
	in, out uint64
	at      time.Time
}

type adapter struct {
	luidKey  string
	luid     windows.LUID
	name     string
	ded, shr uint64
	kmt      uint32
}

type winCollector struct {
	c        *counters
	host, os string
	cpu      CPU
	mod      MemModules
	disks    map[string]diskInfo
	nets     map[uint64]netPrev
	gpus     []adapter
}

func newCollector() Collector {
	w := &winCollector{disks: map[string]diskInfo{}, nets: map[uint64]netPrev{}}
	w.host, _ = os.Hostname()
	w.os = osName()
	w.cpu = cpuStatic()
	w.mod = memModules()
	w.gpus = adapters()
	w.c = openCounters(cUtility, cTime, cPerf, cIdle, cRead, cWrite, cResp, cStandby1, cStandby2, cStandby3, cModified, cEngine, cDed, cShared)
	w.readNets()
	time.Sleep(time.Second)
	return w
}

func (w *winCollector) Collect() Snapshot {
	w.c.collect()
	up, _, _ := getTickCount64.Call()
	s := Snapshot{T: time.Now().UnixMilli(), Host: w.host, OS: w.os, Uptime: int64(up / 1000)}
	w.readCPUMem(&s)
	s.Disks = w.readDisks()
	s.Nets = w.readNets()
	s.GPUs = w.readGPUs()
	return s
}

// ---- processor and memory ----

type performanceInfo struct {
	cb                                                        uint32
	commitTotal, commitLimit, commitPeak                      uintptr
	physTotal, physAvail, cache, kernTotal, kernPaged, kernNP uintptr
	page                                                      uintptr
	handles, procs, threads                                   uint32
}

type memoryStatus struct {
	length, load                                                       uint32
	total, avail, pageTotal, pageAvail, virtTotal, virtAvail, extended uint64
}

func (w *winCollector) readCPUMem(s *Snapshot) {
	s.CPU = w.cpu
	util := w.c.get(cUtility)
	if len(util) == 0 {
		util = w.c.get(cTime)
	}
	s.CPU.Util, s.CPU.Per = perCore(util)
	s.CPU.MHz = w.cpu.BaseMHz
	if p := w.c.sum(cPerf); p > 0 {
		s.CPU.MHz = w.cpu.BaseMHz * p / 100
	}

	var pi performanceInfo
	pi.cb = uint32(unsafe.Sizeof(pi))
	if r, _, _ := getPerformanceInfo.Call(uintptr(unsafe.Pointer(&pi)), uintptr(pi.cb)); r != 0 {
		s.CPU.Procs, s.CPU.Threads, s.CPU.Handles = int(pi.procs), int(pi.threads), int(pi.handles)
		pg := uint64(pi.page)
		s.Mem.Committed, s.Mem.CommitLimit = uint64(pi.commitTotal)*pg, uint64(pi.commitLimit)*pg
		s.Mem.Paged, s.Mem.NonPaged = uint64(pi.kernPaged)*pg, uint64(pi.kernNP)*pg
	}
	var ms memoryStatus
	ms.length = uint32(unsafe.Sizeof(ms))
	if r, _, _ := globalMemoryStatus.Call(uintptr(unsafe.Pointer(&ms))); r != 0 {
		s.Mem.Total, s.Mem.Avail, s.Mem.Used = ms.total, ms.avail, ms.total-ms.avail
	}
	s.Mem.Modified = uint64(w.c.sum(cModified))
	s.Mem.Standby = uint64(w.c.sum(cStandby1) + w.c.sum(cStandby2) + w.c.sum(cStandby3))
	s.Mem.MemModules = w.mod
}

func cpuStatic() (c CPU) {
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE); err == nil {
		c.Name, _, _ = k.GetStringValue("ProcessorNameString")
		c.Name = strings.Join(strings.Fields(c.Name), " ")
		mhz, _, _ := k.GetIntegerValue("~MHz")
		c.BaseMHz = float64(mhz)
		k.Close()
	}
	c.Logical = int(windows.GetActiveProcessorCount(windows.ALL_PROCESSOR_GROUPS))
	const pfVirtFirmware = 21
	on, _, _ := featurePresent.Call(pfVirtFirmware)
	c.Virt = "off"
	if on != 0 || cpuid1ecx()&(1<<31) != 0 { // under a hypervisor Windows hides the flag
		c.Virt = "on"
	}

	const relationAll = 0xffff
	var n uint32
	getTopology.Call(relationAll, 0, uintptr(unsafe.Pointer(&n)))
	if n == 0 {
		return
	}
	b := make([]byte, n)
	if r, _, _ := getTopology.Call(relationAll, uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return
	}
	for b = b[:n]; len(b) >= 16; {
		size := binary.LittleEndian.Uint32(b[4:])
		if size < 16 || int(size) > len(b) {
			break
		}
		switch binary.LittleEndian.Uint32(b) {
		case 0:
			c.Cores++
		case 3:
			c.Sockets++
		case 2:
			sz := uint64(binary.LittleEndian.Uint32(b[12:]))
			switch b[8] {
			case 1:
				c.L1 += sz
			case 2:
				c.L2 += sz
			case 3:
				c.L3 += sz
			}
		}
		b = b[size:]
	}
	return
}

func memModules() (m MemModules) {
	const rsmb = 0x52534D42
	n, _, _ := getFirmwareTable.Call(rsmb, 0, 0, 0)
	if n < 8 {
		return
	}
	b := make([]byte, n)
	if r, _, _ := getFirmwareTable.Call(rsmb, 0, uintptr(unsafe.Pointer(&b[0])), n); r < 8 || r > n {
		return
	}
	return parseSMBIOS(b[8:])
}

func osName() string {
	v := windows.RtlGetVersion()
	name := "Windows 10"
	if v.BuildNumber >= 22000 {
		name = "Windows 11"
	}
	if v.ProductType != 1 {
		name = "Windows Server"
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE); err == nil {
		defer k.Close()
		if d, _, err := k.GetStringValue("DisplayVersion"); err == nil {
			name += " " + d
		}
	}
	return fmt.Sprintf("%s (%d)", name, v.BuildNumber)
}

// ---- disks ----

func (w *winCollector) readDisks() []Disk {
	idle, read, write, resp := w.c.get(cIdle), w.c.get(cRead), w.c.get(cWrite), w.c.get(cResp)
	out := []Disk{}
	for inst, v := range idle {
		id, letters, ok := parseDiskInstance(inst)
		if !ok {
			continue
		}
		info, seen := w.disks[inst]
		if !seen {
			info = queryDisk(id)
			w.disks[inst] = info
		}
		out = append(out, Disk{ID: id, Letters: letters, Model: info.model, Kind: info.kind, Size: info.size,
			Active: clamp(100-v, 0, 100), Read: read[inst], Write: write[inst], RespMs: resp[inst] * 1000})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out
}

func queryDisk(id int) (d diskInfo) {
	const (
		ioctlQueryProperty = 0x2D1400
		ioctlGeometryEx    = 0x700A0
	)
	p, _ := windows.UTF16PtrFromString(fmt.Sprintf(`\\.\PhysicalDrive%d`, id))
	// Access 0 is enough for these questions and needs no administrator.
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	var n uint32
	buf := make([]byte, 1024)
	ask := func(prop uint32) bool {
		q := [3]uint32{prop}
		return windows.DeviceIoControl(h, ioctlQueryProperty, (*byte)(unsafe.Pointer(&q[0])), 12, &buf[0], uint32(len(buf)), &n, nil) == nil
	}
	if ask(0) && n >= 32 {
		str := func(at int) string {
			o := int(binary.LittleEndian.Uint32(buf[at:]))
			if o == 0 || o >= int(n) {
				return ""
			}
			s, _, _ := strings.Cut(string(buf[o:n]), "\x00")
			return strings.TrimSpace(s)
		}
		d.model = strings.TrimSpace(str(12) + " " + str(16))
	}
	if ask(7) && n >= 9 {
		d.kind = "SSD"
		if buf[8] != 0 {
			d.kind = "HDD"
		}
	}
	if windows.DeviceIoControl(h, ioctlGeometryEx, nil, 0, &buf[0], uint32(len(buf)), &n, nil) == nil && n >= 32 {
		d.size = binary.LittleEndian.Uint64(buf[24:])
	}
	return
}

// ---- network ----

func (w *winCollector) readNets() []Net {
	out := []Net{}
	var t *windows.MibIfTable2
	if windows.GetIfTable2Ex(windows.MibIfEntryNormal, &t) != nil {
		return out
	}
	defer windows.FreeMibTable(unsafe.Pointer(t))
	now := time.Now()
	for _, r := range unsafe.Slice(&t.Table[0], t.NumEntries) {
		kind := map[uint32]string{6: "ethernet", 71: "wifi", 243: "mobile", 244: "mobile"}[r.Type]
		const filterInterface = 2
		if kind == "" || r.InterfaceAndOperStatusFlags&filterInterface != 0 || r.OperStatus != windows.IfOperStatusUp {
			continue
		}
		prev, seen := w.nets[r.InterfaceLuid]
		w.nets[r.InterfaceLuid] = netPrev{r.InOctets, r.OutOctets, now}
		v4, v6 := ifaceAddrs(int(r.InterfaceIndex))
		if v4 == "" && v6 == "" {
			continue
		}
		n := Net{ID: fmt.Sprintf("%x", r.InterfaceLuid), Name: windows.UTF16ToString(r.Alias[:]), Desc: windows.UTF16ToString(r.Description[:]), Kind: kind, IPv4: v4, IPv6: v6}
		if r.ReceiveLinkSpeed != math.MaxUint64 {
			n.Link = r.ReceiveLinkSpeed
		}
		if dt := now.Sub(prev.at).Seconds(); seen && dt > 0 && r.InOctets >= prev.in && r.OutOctets >= prev.out {
			n.Recv, n.Send = float64(r.InOctets-prev.in)/dt, float64(r.OutOctets-prev.out)/dt
		}
		out = append(out, n)
	}
	return out
}

func ifaceAddrs(index int) (v4, v6 string) {
	ifc, err := net.InterfaceByIndex(index)
	if err != nil {
		return
	}
	addrs, _ := ifc.Addrs()
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		if n.IP.To4() != nil {
			if v4 == "" {
				v4 = n.IP.String()
			}
		} else if v6 == "" {
			v6 = n.IP.String()
		}
	}
	return
}

// ---- graphics ----

type dxgiDesc1 struct {
	description                       [128]uint16
	vendor, device, subsys, revision  uint32
	dedVideo, dedSystem, sharedSystem uintptr
	luid                              windows.LUID
	flags                             uint32
}

// comCall calls a method by its position in a COM object's table.
func comCall(obj unsafe.Pointer, method int, args ...uintptr) uintptr {
	table := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(table, method*int(unsafe.Sizeof(uintptr(0)))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, args...)...)
	return r
}

func adapters() (out []adapter) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if createDXGIFactory1.Find() != nil {
		return
	}
	iid := windows.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	var factory unsafe.Pointer
	if r, _, _ := createDXGIFactory1.Call(uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&factory))); int32(r) < 0 || factory == nil {
		return
	}
	defer comCall(factory, 2)
	for i := range 16 {
		var a unsafe.Pointer
		if r := comCall(factory, 12, uintptr(i), uintptr(unsafe.Pointer(&a))); int32(r) < 0 || a == nil {
			break
		}
		var d dxgiDesc1
		r := comCall(a, 10, uintptr(unsafe.Pointer(&d)))
		comCall(a, 2)
		const softwareAdapter = 2
		basicRender := d.vendor == 0x1414 && d.device == 0x8c // not always flagged as software
		if int32(r) < 0 || d.flags&softwareAdapter != 0 || basicRender {
			continue
		}
		g := adapter{luid: d.luid, name: windows.UTF16ToString(d.description[:]), ded: uint64(d.dedVideo), shr: uint64(d.sharedSystem)}
		g.luidKey = fmt.Sprintf("0x%08x_0x%08x", uint32(d.luid.HighPart), d.luid.LowPart)
		g.kmt = openKMT(d.luid)
		out = append(out, g)
	}
	return
}

func openKMT(l windows.LUID) uint32 {
	if kmtOpenFromLuid.Find() != nil || kmtQueryInfo.Find() != nil {
		return 0
	}
	q := struct {
		luid   windows.LUID
		handle uint32
	}{luid: l}
	if r, _, _ := kmtOpenFromLuid.Call(uintptr(unsafe.Pointer(&q))); r != 0 {
		return 0
	}
	return q.handle
}

// gpuTemp asks the driver through the same interface Task Manager uses.
func gpuTemp(h uint32) float64 {
	if h == 0 {
		return 0
	}
	var p struct {
		index                              uint32
		memFreq, maxMem, maxMemOC, bw, pci uint64
		fan, power, temp                   uint32
		override                           uint8
	}
	const adapterPerfData = 62
	q := struct {
		handle, kind uint32
		data         unsafe.Pointer
		size         uint32
	}{h, adapterPerfData, unsafe.Pointer(&p), uint32(unsafe.Sizeof(p))}
	if r, _, _ := kmtQueryInfo.Call(uintptr(unsafe.Pointer(&q))); r != 0 {
		return 0
	}
	if t := float64(p.temp) / 10; t > 0 && t < 150 {
		return t
	}
	return 0
}

func (w *winCollector) readGPUs() []GPU {
	loads := gpuLoads(w.c.get(cEngine))
	mem := func(path string) map[string]uint64 {
		m := map[string]uint64{}
		for inst, v := range w.c.get(path) {
			if luid, _, _, ok := parseGPUInstance(inst); ok {
				m[luid] += uint64(v)
			}
		}
		return m
	}
	ded, shr := mem(cDed), mem(cShared)
	out := []GPU{}
	for _, a := range w.gpus {
		l := loads[a.luidKey]
		if l.engines == nil {
			l.engines = []Engine{}
		}
		out = append(out, GPU{ID: a.luidKey, Name: a.name, Util: l.util, Engines: l.engines, DedUsed: ded[a.luidKey], DedTotal: a.ded, ShUsed: shr[a.luidKey], ShTotal: a.shr, Temp: gpuTemp(a.kmt)})
	}
	return out
}
