package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/host"
	"github.com/shirou/gopsutil/v3/mem"
	"github.com/shirou/gopsutil/v3/net"
	"github.com/shirou/gopsutil/v3/process"
)

func fmtBytes(b uint64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	v := float64(b)
	for _, u := range units {
		if v < 1024 {
			return fmt.Sprintf("%.1f %s", v, u)
		}
		v /= 1024
	}
	return fmt.Sprintf("%.1f PB", v)
}

func fmtUptime(secs uint64) string {
	d := secs / 86400
	h := (secs % 86400) / 3600
	m := (secs % 3600) / 60
	return fmt.Sprintf("%dd %dh %dm", d, h, m)
}

func barColor(pct float64) tcell.Color {
	switch {
	case pct < 60:
		return tcell.ColorGreen
	case pct < 85:
		return tcell.ColorYellow
	default:
		return tcell.ColorRed
	}
}

func drawText(s tcell.Screen, x, y int, style tcell.Style, text string) {
	for i, r := range text {
		s.SetContent(x+i, y, r, nil, style)
	}
}

func drawBox(s tcell.Screen, x, y, w, h int, title string) {
	style := tcell.StyleDefault.Foreground(tcell.ColorTeal)
	s.SetContent(x, y, 0x256D, nil, style)
	s.SetContent(x+w-1, y, 0x256E, nil, style)
	s.SetContent(x, y+h-1, 0x2570, nil, style)
	s.SetContent(x+w-1, y+h-1, 0x256F, nil, style)
	for i := 1; i < w-1; i++ {
		s.SetContent(x+i, y, 0x2500, nil, style)
		s.SetContent(x+i, y+h-1, 0x2500, nil, style)
	}
	for j := 1; j < h-1; j++ {
		s.SetContent(x, y+j, 0x2502, nil, style)
		s.SetContent(x+w-1, y+j, 0x2502, nil, style)
	}
	if title != "" {
		t := " " + title + " "
		drawText(s, x+2, y, style.Bold(true), t)
	}
}

func drawBar(s tcell.Screen, x, y int, pct float64, width int) {
	filled := int(math.Round(pct / 100 * float64(width)))
	if filled > width {
		filled = width
	}
	col := barColor(pct)
	for i := 0; i < filled; i++ {
		s.SetContent(x+i, y, 0x2588, nil, tcell.StyleDefault.Foreground(col))
	}
	for i := filled; i < width; i++ {
		s.SetContent(x+i, y, 0x2591, nil, tcell.StyleDefault.Foreground(tcell.ColorGray))
	}
}

type netSample struct {
	sent, recv uint64
	t          time.Time
}

type App struct {
	screen  tcell.Screen
	prevNet map[string]netSample
}

func (a *App) drawHeader(w int) {
	info, _ := host.Info()
	hostname, os, ver, uptime := "", "", "", ""
	if info != nil {
		hostname = info.Hostname
		os = info.OS
		ver = info.PlatformVersion
		uptime = fmtUptime(info.Uptime)
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	line := fmt.Sprintf("  %s  |  %s %s  |  Up: %s  |  %s", hostname, os, ver, uptime, now)
	drawBox(a.screen, 0, 0, w, 3, "System Monitor")
	drawText(a.screen, 2, 1, tcell.StyleDefault.Foreground(tcell.ColorWhite).Bold(true), line)
}

func (a *App) drawCPU(x, y, w, h int) {
	drawBox(a.screen, x, y, w, h, "CPU")
	percents, _ := cpu.Percent(0, false)
	perCore, _ := cpu.Percent(0, true)

	row := y + 1
	if len(percents) > 0 {
		pct := percents[0]
		label := fmt.Sprintf("  Total   %5.1f%%  ", pct)
		drawText(a.screen, x+1, row, tcell.StyleDefault, label)
		drawBar(a.screen, x+1+len(label), row, pct, w-len(label)-3)
		row += 2
	}
	for i, pct := range perCore {
		if row >= y+h-1 {
			break
		}
		label := fmt.Sprintf("  Core %-2d  %5.1f%%  ", i, pct)
		drawText(a.screen, x+1, row, tcell.StyleDefault, label)
		drawBar(a.screen, x+1+len(label), row, pct, w-len(label)-3)
		row++
	}
}

func (a *App) drawMemory(x, y, w, h int) {
	drawBox(a.screen, x, y, w, h, "Memory")
	v, _ := mem.VirtualMemory()
	sw, _ := mem.SwapMemory()

	row := y + 1
	if v != nil {
		line := fmt.Sprintf("  RAM   %.1f / %.1f GB", float64(v.Used)/1e9, float64(v.Total)/1e9)
		drawText(a.screen, x+1, row, tcell.StyleDefault, line)
		row++
		drawBar(a.screen, x+9, row, v.UsedPercent, w-12)
		row += 2
	}
	if sw != nil && sw.Total > 0 {
		line := fmt.Sprintf("  Swap  %.1f / %.1f GB", float64(sw.Used)/1e9, float64(sw.Total)/1e9)
		drawText(a.screen, x+1, row, tcell.StyleDefault, line)
		row++
		drawBar(a.screen, x+9, row, sw.UsedPercent, w-12)
	}
}

func (a *App) drawNetwork(x, y, w, h int) {
	drawBox(a.screen, x, y, w, h, "Network")
	ifaces, _ := net.IOCounters(true)
	now := time.Now()
	row := y + 1
	newPrev := make(map[string]netSample)

	for _, iface := range ifaces {
		lower := strings.ToLower(iface.Name)
		if lower == "lo" || strings.HasPrefix(lower, "loopback") {
			continue
		}
		newPrev[iface.Name] = netSample{iface.BytesSent, iface.BytesRecv, now}
		if row >= y+h-1 {
			continue
		}
		name := iface.Name
		if len(name) > w-4 {
			name = name[:w-4]
		}
		drawText(a.screen, x+2, row, tcell.StyleDefault.Bold(true), name)
		row++
		if prev, ok := a.prevNet[iface.Name]; ok && row+1 < y+h-1 {
			dt := now.Sub(prev.t).Seconds()
			if dt > 0 {
				up := uint64(float64(iface.BytesSent-prev.sent) / dt)
				dn := uint64(float64(iface.BytesRecv-prev.recv) / dt)
				drawText(a.screen, x+2, row, tcell.StyleDefault.Foreground(tcell.ColorGreen),
					fmt.Sprintf("  up %s/s", fmtBytes(up)))
				row++
				drawText(a.screen, x+2, row, tcell.StyleDefault.Foreground(tcell.ColorBlue),
					fmt.Sprintf("  dn %s/s", fmtBytes(dn)))
				row++
			}
		}
		row++
	}
	a.prevNet = newPrev
}

func (a *App) drawDisk(x, y, w, h int) {
	drawBox(a.screen, x, y, w, h, "Disk")
	parts, _ := disk.Partitions(false)
	row := y + 1
	for _, p := range parts {
		if row >= y+h-1 {
			break
		}
		usage, err := disk.Usage(p.Mountpoint)
		if err != nil {
			continue
		}
		mp := p.Mountpoint
		if len(mp) > 7 {
			mp = mp[:7]
		}
		line := fmt.Sprintf("  %-7s %.0f/%.0f GB", mp, float64(usage.Used)/1e9, float64(usage.Total)/1e9)
		drawText(a.screen, x+1, row, tcell.StyleDefault, line)
		row++
		if row < y+h-1 {
			drawBar(a.screen, x+10, row, usage.UsedPercent, w-13)
			row += 2
		}
	}
}

type procInfo struct {
	pid    int32
	name   string
	cpu    float64
	memMB  float64
	status string
}

func (a *App) drawProcesses(x, y, w, h int) {
	drawBox(a.screen, x, y, w, h, "Top Processes")
	hdr := fmt.Sprintf("  %-7s %-22s %7s %10s  %-10s", "PID", "Name", "CPU%", "Memory", "Status")
	drawText(a.screen, x+1, y+1, tcell.StyleDefault.Bold(true).Underline(true), hdr)

	procs, _ := process.Processes()
	var list []procInfo
	for _, p := range procs {
		name, _ := p.Name()
		cpuPct, _ := p.CPUPercent()
		mi, _ := p.MemoryInfo()
		st, _ := p.Status()
		memMB := 0.0
		if mi != nil {
			memMB = float64(mi.RSS) / 1e6
		}
		status := ""
		if len(st) > 0 {
			status = st[0]
		}
		list = append(list, procInfo{p.Pid, name, cpuPct, memMB, status})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].cpu > list[j].cpu })

	row := y + 2
	for _, p := range list {
		if row >= y+h-1 {
			break
		}
		name := p.name
		if len(name) > 22 {
			name = name[:22]
		}
		col := tcell.ColorGreen
		if p.cpu >= 20 {
			col = tcell.ColorYellow
		}
		if p.cpu >= 50 {
			col = tcell.ColorRed
		}
		line := fmt.Sprintf("  %-7d %-22s %6.1f%% %8.1f MB  %-10s",
			p.pid, name, p.cpu, p.memMB, p.status)
		drawText(a.screen, x+1, row, tcell.StyleDefault.Foreground(col), line)
		row++
	}
}

func main() {
	s, err := tcell.NewScreen()
	if err != nil {
		panic(err)
	}
	if err := s.Init(); err != nil {
		panic(err)
	}
	defer s.Fini()

	app := &App{
		screen:  s,
		prevNet: make(map[string]netSample),
	}

	quit := make(chan struct{})
	go func() {
		for {
			ev := s.PollEvent()
			if key, ok := ev.(*tcell.EventKey); ok {
				if key.Key() == tcell.KeyEscape || key.Rune() == 'q' {
					close(quit)
					return
				}
			}
		}
	}()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-quit:
			return
		case <-ticker.C:
			s.Clear()
			w, h := s.Size()
			topH := 3
			midH := 13
			netDiskH := 10
			procH := h - topH - midH - netDiskH

			app.drawHeader(w)
			app.drawCPU(0, topH, w/2, midH)
			app.drawMemory(w/2, topH, w-w/2, midH)
			app.drawNetwork(0, topH+midH, w/2, netDiskH)
			app.drawDisk(w/2, topH+midH, w-w/2, netDiskH)
			if procH > 3 {
				app.drawProcesses(0, topH+midH+netDiskH, w, procH)
			}
			s.Show()
		}
	}
}
