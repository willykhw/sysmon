import psutil
import platform
import time
from datetime import timedelta
from rich.live import Live
from rich.layout import Layout
from rich.panel import Panel
from rich.table import Table
from rich.console import Console
from rich import box


def make_bar(percent, width=20):
    filled = int(percent / 100 * width)
    bar = "█" * filled + "░" * (width - filled)
    color = "green" if percent < 60 else "yellow" if percent < 85 else "red"
    return f"[{color}]{bar}[/{color}] {percent:5.1f}%"


def fmt_bytes(n):
    for unit in ["B", "KB", "MB", "GB", "TB"]:
        if n < 1024:
            return f"{n:.1f} {unit}"
        n /= 1024
    return f"{n:.1f} PB"


def get_uptime():
    uptime = timedelta(seconds=int(time.time() - psutil.boot_time()))
    h, rem = divmod(uptime.seconds, 3600)
    m, _ = divmod(rem, 60)
    return f"{uptime.days}d {h}h {m}m"


def build_header():
    now = time.strftime("%Y-%m-%d %H:%M:%S")
    return Panel(
        f"  [bold white]{platform.node()}[/bold white]"
        f"  |  {platform.system()} {platform.release()}"
        f"  |  Up: {get_uptime()}"
        f"  |  [dim]{now}[/dim]",
        box=box.ROUNDED,
        style="bold cyan",
    )


def build_cpu():
    overall = psutil.cpu_percent(interval=None)
    per_core = psutil.cpu_percent(interval=None, percpu=True)
    freq = psutil.cpu_freq()
    freq_str = f"{freq.current:.0f} MHz" if freq else ""

    lines = [f"  Total   {make_bar(overall)}  [dim]{freq_str}[/dim]", ""]
    for i, pct in enumerate(per_core):
        lines.append(f"  Core {i:<2}  {make_bar(pct)}")

    return Panel("\n".join(lines), title="[bold]CPU[/bold]", box=box.ROUNDED)


def build_memory():
    ram = psutil.virtual_memory()
    swap = psutil.swap_memory()

    ram_used = ram.used / 1024**3
    ram_total = ram.total / 1024**3
    swap_used = swap.used / 1024**3
    swap_total = swap.total / 1024**3

    lines = [
        f"  RAM   {ram_used:.1f} / {ram_total:.1f} GB",
        f"        {make_bar(ram.percent)}",
        "",
        f"  Swap  {swap_used:.1f} / {swap_total:.1f} GB",
        f"        {make_bar(swap.percent) if swap.total > 0 else '  [dim]N/A[/dim]'}",
    ]
    return Panel("\n".join(lines), title="[bold]Memory[/bold]", box=box.ROUNDED)


def build_network(prev):
    net = psutil.net_io_counters(pernic=True)
    now = time.time()
    lines = []
    new_prev = {}

    for nic, stats in net.items():
        if nic.lower().startswith("loopback"):
            continue
        new_prev[nic] = {"sent": stats.bytes_sent, "recv": stats.bytes_recv, "t": now}
        if nic in prev:
            dt = now - prev[nic]["t"] or 1
            up = (stats.bytes_sent - prev[nic]["sent"]) / dt
            down = (stats.bytes_recv - prev[nic]["recv"]) / dt
            lines.append(f"  [bold]{nic[:22]}[/bold]")
            lines.append(f"    [green]up[/green] {fmt_bytes(up)}/s")
            lines.append(f"    [blue]dn[/blue] {fmt_bytes(down)}/s")
            lines.append("")

    content = "\n".join(lines).rstrip() if lines else "  [dim]Initializing...[/dim]"
    return Panel(content, title="[bold]Network[/bold]", box=box.ROUNDED), new_prev


def build_disk():
    lines = []
    for part in psutil.disk_partitions():
        try:
            usage = psutil.disk_usage(part.mountpoint)
            used = usage.used / 1024**3
            total = usage.total / 1024**3
            lines.append(f"  {part.mountpoint:<6}  {used:.0f} / {total:.0f} GB")
            lines.append(f"          {make_bar(usage.percent)}")
            lines.append("")
        except PermissionError:
            pass

    content = "\n".join(lines).rstrip() if lines else "  [dim]No disks[/dim]"
    return Panel(content, title="[bold]Disk[/bold]", box=box.ROUNDED)


def build_processes():
    table = Table(box=box.SIMPLE, expand=True, show_header=True, header_style="bold")
    table.add_column("PID", width=7)
    table.add_column("Name", min_width=22)
    table.add_column("CPU%", width=7)
    table.add_column("Memory", width=10)
    table.add_column("Status", width=10)

    procs = []
    for p in psutil.process_iter(["pid", "name", "cpu_percent", "memory_info", "status"]):
        try:
            procs.append(p.info)
        except (psutil.NoSuchProcess, psutil.AccessDenied):
            pass

    procs.sort(key=lambda x: x["cpu_percent"] or 0, reverse=True)

    for p in procs[:12]:
        cpu = p["cpu_percent"] or 0
        mem = p["memory_info"].rss / 1024**2 if p["memory_info"] else 0
        color = "green" if cpu < 20 else "yellow" if cpu < 50 else "red"
        table.add_row(
            str(p["pid"]),
            (p["name"] or "")[:22],
            f"[{color}]{cpu:.1f}%[/{color}]",
            f"{mem:.1f} MB",
            p["status"] or "",
        )

    return Panel(table, title="[bold]Top Processes[/bold]", box=box.ROUNDED)


def main():
    console = Console()

    psutil.cpu_percent(interval=None)
    psutil.cpu_percent(interval=None, percpu=True)

    prev_net = {
        nic: {"sent": s.bytes_sent, "recv": s.bytes_recv, "t": time.time()}
        for nic, s in psutil.net_io_counters(pernic=True).items()
    }
    time.sleep(0.5)

    with Live(console=console, refresh_per_second=1, screen=True) as live:
        while True:
            net_panel, prev_net = build_network(prev_net)

            layout = Layout()
            layout.split_column(
                Layout(build_header(), name="header", size=3),
                Layout(name="top", size=12),
                Layout(name="mid", size=9),
                Layout(build_processes(), name="bottom"),
            )
            layout["top"].split_row(
                Layout(build_cpu()),
                Layout(build_memory()),
            )
            layout["mid"].split_row(
                Layout(net_panel),
                Layout(build_disk()),
            )

            live.update(layout)
            time.sleep(1)


if __name__ == "__main__":
    main()
