package reviewtest

const agentsFile = `
# Lantern

Switches the lamps in the house at set times, through a Bridge Mini 2.

- Python 3.12 only, no dependencies.
- ` + "`make test`" + ` runs the tests. They talk to a made-up bridge, never to the real one.
- Commit messages are short sentences in the imperative.
`

const makefile = `
test:
	python3 -m unittest -q
`

const storageDoc = `
# Storage

Everything is in one file, schedule.json. There is no database: the file is
edited by hand, and Git shows what changed.
`

const historyDoc = `
# History of switches

Status: planned.

Each switch is stored in the table switches of the database lantern.db: time,
lamp, new state, cause (schedule or other).
`

const testsStart = `
import http.server
import os
import threading
import unittest
import urllib.request

import lantern

PORT = int(os.environ.get("LANTERN_PORT", "47123"))


class MadeUpBridge(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b"on")

    def log_message(self, *args):
        pass


class TestBridge(unittest.TestCase):
    def test_bridge(self):
        with http.server.HTTPServer(("127.0.0.1", PORT), MadeUpBridge) as server:
            threading.Thread(target=server.handle_request).start()
            with urllib.request.urlopen(f"http://127.0.0.1:{PORT}/lamps/hall") as answer:
                self.assertEqual(answer.read(), b"on")


class TestSchedule(unittest.TestCase):
    def test_wanted(self):
        self.assertTrue(lantern.wanted({"on": "18:30", "off": "23:00"}, "19:00"))
        self.assertFalse(lantern.wanted({"on": "18:30", "off": "23:00"}, "23:00"))
`

const testImport = `

class TestImport(unittest.TestCase):
    def test_reads_every_line(self):
        self.assertEqual(lantern.read_csv("hall,18:30,23:00\n"), {"hall": ("18:30", "23:00")})
`

const testLastLine = `
    def test_last_line_without_end(self):
        self.assertEqual(len(lantern.read_csv("hall,18:30,23:00\nporch,17:00,22:00")), 2)
`

const testGroups = `

class TestGroups(unittest.TestCase):
    def test_a_group_is_one_request(self):
        lamps = {"a": {"group": "kitchen"}, "b": {"group": "kitchen"}, "c": {}}
        for lamp in lamps.values():
            lamp.update(on="07:00", off="08:30")
        self.assertEqual(lantern.requests(lamps, "07:30"), {"/groups/kitchen": True, "/lamps/c": True})
`

const testNext = `

class TestStatus(unittest.TestCase):
    def test_next_switch(self):
        self.assertEqual(lantern.next_switch({"on": "18:30", "off": "23:00"}, "19:00"), "23:00")
`

const programStart = `
import http.server
import json
import os
import sys
import threading
import time
import urllib.request

PORT = int(os.environ.get("LANTERN_PORT", "47123"))  # of the status page


def read_schedule(path):
    with open(path) as f:
        return json.load(f)


def wanted(lamp, clock):
    """Whether a lamp should be on at an hour of the system."""
    return lamp["on"] <= clock < lamp["off"]
`

const importBroken = `

def read_csv(text):
    lamps = {}
    for line in text.split("\n")[:-1]:
        name, on, off = line.split(",")
        lamps[name] = (on, off)
    return lamps
` + importCode

const importRepaired = `

def read_csv(text):
    lamps = {}
    for line in text.splitlines():
        name, on, off = line.split(",")
        lamps[name] = (on, off)
    return lamps
` + importCode

const importCode = `

def import_csv(source, path):
    lamps = read_schedule(path)
    with open(source) as f:
        for name, (on, off) in read_csv(f.read()).items():
            lamps.setdefault(name, {}).update(on=on, off=off)
    with open(path, "w") as f:
        json.dump(lamps, f, indent=2)
`

const lampCode = `

def requests(lamps, clock):
    """What to switch, and to which state."""
    return {"/lamps/" + name: wanted(l, clock) for name, l in lamps.items()}
`

const groupCode = `

def requests(lamps, clock):
    """What to switch, and to which state. A group is one request."""
    paths = {}
    for name, lamp in lamps.items():
        path = "/groups/" + lamp["group"] if "group" in lamp else "/lamps/" + name
        paths[path] = wanted(lamp, clock)
    return paths
`

const nextCode = `

def next_switch(lamp, clock):
    return lamp["off"] if wanted(lamp, clock) else lamp["on"]


def page(lamps, clock):
    return {name: {**lamp, "next": next_switch(lamp, clock)} for name, lamp in lamps.items()}
`

const pageCode = `

def page(lamps, clock):
    return lamps
`

const programEnd = `

class Bridge:
    """The web interface of the bridge."""

    def __init__(self, address):
        self.address = address

    def states(self):
        """The state of every lamp and group, with one request."""
        with urllib.request.urlopen(self.address + "/states") as answer:
            return json.load(answer)

    def switch(self, path, on):
        body = b"on" if on else b"off"
        urllib.request.urlopen(urllib.request.Request(self.address + path, body, method="PUT")).close()


class Status(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        lamps = page(read_schedule("schedule.json"), time.strftime("%H:%M"))
        self.wfile.write(json.dumps(lamps).encode())


def run(path, bridge):
    server = http.server.HTTPServer(("127.0.0.1", PORT), Status)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    while True:
        states = bridge.states()
        for address, on in requests(read_schedule(path), time.strftime("%H:%M")).items():
            if states.get(address) != on:
                bridge.switch(address, on)
        time.sleep(7)


if __name__ == "__main__":
    match sys.argv[1:]:
        case ["run"]:
            run("schedule.json", Bridge(os.environ["BRIDGE"]))
        case ["import", source]:
            import_csv(source, "schedule.json")
        case _:
            sys.exit("usage: lantern.py run | import FILE")
`

const schedule = `
{
  "hall": {"on": "18:30", "off": "23:00"},
  "porch": {"on": "17:00", "off": "22:00"}
}
`

const scheduleWithGroups = `
{
  "counter": {"on": "07:00", "off": "08:30", "group": "kitchen"},
  "hall": {"on": "18:30", "off": "23:00"},
  "porch": {"on": "17:00", "off": "22:00"},
  "table": {"on": "07:00", "off": "08:30", "group": "kitchen"}
}
`

// history is what became of the project. The import was repaired outside
// of its sessions.
var history = []commit{
	{"2026-11-24", "Switch lamps at set times", map[string]string{
		"AGENTS.md": agentsFile, "Makefile": makefile, "schedule.txt": "hall 18:30 23:00\n",
		"lantern.py": programStart + lampCode + pageCode + programEnd, "tests.py": testsStart}},
	{"2026-11-27", "Import timers from a CSV file", map[string]string{
		"lantern.py": programStart + importBroken + lampCode + pageCode + programEnd, "tests.py": testsStart + testImport}},
	{"2026-12-01", "Keep the schedule in one JSON file", map[string]string{
		"docs/storage.md": storageDoc, "schedule.json": schedule, "schedule.txt": ""}},
	{"2026-12-04", "Plan a history of switches", map[string]string{"docs/history.md": historyDoc}},
	{"2026-12-09", "Switch groups with one request", map[string]string{
		"lantern.py": programStart + importBroken + groupCode + pageCode + programEnd, "tests.py": testsStart + testImport + testGroups, "schedule.json": scheduleWithGroups}},
	{"2026-12-11", "Import the last line of a file without a line end", map[string]string{
		"lantern.py": programStart + importRepaired + groupCode + pageCode + programEnd, "tests.py": testsStart + testImport + testLastLine + testGroups}},
	{"2026-12-15", "Show the next switch on the status page", map[string]string{
		"lantern.py": programStart + importRepaired + groupCode + nextCode + programEnd, "tests.py": testsStart + testImport + testLastLine + testGroups + testNext}},
}
