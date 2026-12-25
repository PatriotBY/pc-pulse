package main

// Snapshot is one second of readings. Field names are short because a full
// minute of them is sent when a phone connects.
type Snapshot struct {
	T      int64  `json:"t"` // unix milliseconds
	Host   string `json:"host"`
	OS     string `json:"os"`
	Uptime int64  `json:"uptime"` // seconds
	CPU    CPU    `json:"cpu"`
	Mem    Mem    `json:"mem"`
	Disks  []Disk `json:"disks"`
	Nets   []Net  `json:"nets"`
	GPUs   []GPU  `json:"gpus"`
}

type CPU struct {
	Name    string    `json:"name"`
	Util    float64   `json:"util"` // percent
	Per     []float64 `json:"per"`  // percent per logical processor
	MHz     float64   `json:"mhz"`
	BaseMHz float64   `json:"baseMhz"`
	Sockets int       `json:"sockets"`
	Cores   int       `json:"cores"`
	Logical int       `json:"logical"`
	Procs   int       `json:"procs"`
	Threads int       `json:"threads"`
	Handles int       `json:"handles"`
	Virt    string    `json:"virt"` // on, off or empty when unknown
	L1      uint64    `json:"l1"`
	L2      uint64    `json:"l2"`
	L3      uint64    `json:"l3"`
}

type Mem struct {
	Total       uint64 `json:"total"`
	Used        uint64 `json:"used"`
	Avail       uint64 `json:"avail"`
	Modified    uint64 `json:"modified"`
	Standby     uint64 `json:"standby"`
	Committed   uint64 `json:"committed"`
	CommitLimit uint64 `json:"commitLimit"`
	Paged       uint64 `json:"paged"`
	NonPaged    uint64 `json:"nonPaged"`
	MemModules
}

type MemModules struct {
	Installed uint64 `json:"installed"`
	MTs       int    `json:"mts"`
	Kind      string `json:"kind"`
	Form      string `json:"form"`
	SlotsUsed int    `json:"slotsUsed"`
	Slots     int    `json:"slots"`
}

type Disk struct {
	ID      int     `json:"id"`
	Letters string  `json:"letters"`
	Model   string  `json:"model"`
	Kind    string  `json:"kind"` // SSD, HDD or empty
	Size    uint64  `json:"size"`
	Active  float64 `json:"active"` // percent
	Read    float64 `json:"read"`   // bytes per second
	Write   float64 `json:"write"`
	RespMs  float64 `json:"respMs"`
}

type Net struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	Desc string  `json:"desc"`
	Kind string  `json:"kind"` // wifi, ethernet or mobile
	Send float64 `json:"send"` // bytes per second
	Recv float64 `json:"recv"`
	Link uint64  `json:"link"` // bits per second
	IPv4 string  `json:"ipv4"`
	IPv6 string  `json:"ipv6"`
}

type GPU struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Util     float64  `json:"util"`
	Engines  []Engine `json:"engines"`
	DedUsed  uint64   `json:"dedUsed"`
	DedTotal uint64   `json:"dedTotal"`
	ShUsed   uint64   `json:"shUsed"`
	ShTotal  uint64   `json:"shTotal"`
	Temp     float64  `json:"temp"` // Celsius, 0 when the driver does not report it
}

type Engine struct {
	Name string  `json:"name"`
	Util float64 `json:"util"`
}

// Collector returns one reading per call. Implementations are used from a
// single goroutine only.
type Collector interface {
	Collect() Snapshot
}
