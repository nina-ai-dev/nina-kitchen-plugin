#!/usr/bin/env python3
"""The kitchen plugin and Nina's ontology together: two programs, each on its own, and this script as the link
between them (a design check: no Go, no model, no semantic world; the readings are given by hand).

  1. the bridge, checked against her ontology and the kitchen's rules
  2. an evening across the two programs

The link's part, as this script plays it, is the reference for the runtime (ontology/RUNTIME.md):
a verb the bridge offers is asked of her as its deed on its class; a mild deed goes ahead, a lasting one is held and
weighed, and goes ahead only if `weigh` is left and no `doubt` came; a done verb is noted; a report becomes her
edges and at most one idea; her own proposal on one of the plugin's classes is carried out by the verb offering it.

    METISC=… plugins/kitchen/joint.py
"""
import os, re, subprocess, sys
from collections import Counter

import yaml

HERE = os.path.dirname(os.path.abspath(__file__))
ONTO = os.path.join(HERE, "..", "..", "ontology")
sys.path.insert(0, ONTO)
import check as C
from weights import sample

KEEP_ONTO, KEEP_KITCHEN = ("going(",), ("potential", "under_way", "waiting", "paused", "tools_", "supplies")
B = yaml.safe_load(open(os.path.join(HERE, "bridge.yaml")))
OK = True


def say(ok, what, got=""):
    global OK
    OK &= bool(ok)
    print(f"  {'pass' if ok else 'FAIL'}  {what}" + (f"   [{got}]" if got else ""))


class Prog:
    def __init__(self, world, keep, start=(), *, weighted=False):
        self.world, self.keep, self.state = world, keep, Counter(start)
        self.weighted = weighted

    def beat(self, *atoms):
        st = self.state + Counter(atoms)
        if self.weighted:
            _, fin = sample(self.world, st)
        else:
            p = os.path.join(os.path.dirname(self.world), "joint_case.llp")
            src = re.sub(r"(?m)^#.*\n", "", open(self.world).read())
            open(p, "w").write(src + "".join(f"#init {a} {n}\n" for a, n in st.items()) + "#steps 40\n#seeds 1\n")
            out = subprocess.run([C.METISC, "--run", p], capture_output=True, text=True).stdout
            os.remove(p)
            fin = Counter({k: int(v) for k, v in (x.rsplit(":", 1) for x in re.search(r"^F 1 \S+ ?(.*)$", out, re.M).group(1).split())})
        new = sorted(a for a in fin - st if not a.startswith(self.keep + ("want(", "want_from(")))
        self.state = Counter({a: n for a, n in fin.items() if a.startswith(self.keep)})
        return new, fin


class Link:
    def __init__(self):
        self.onto = Prog(os.path.join(ONTO, "sim", "world.llp"), KEEP_ONTO, weighted=True)
        self.kitchen = Prog(os.path.join(HERE, "sim", "world.llp"), KEEP_KITCHEN, ["potential", "tools_free"])
        self.log = []

    def carry(self, cmd, readings):
        new, fin = self.kitchen.beat(f"cmd({cmd})", *readings)
        done = f"done({cmd})" in new
        self.log.append(f"kitchen {cmd}: {'done' if done else 'refused'}")
        said = []
        if done and cmd in B["noted"]:
            d, k = B["noted"][cmd]
            said += self.tell(f"noted({d},{k})")
        for r, m in B["reports"].items():
            if r in new:
                self.log.append(f"kitchen reports {r}")
                if m.get("noted"):
                    said += self.tell("noted(%s,%s)" % tuple(m["noted"]))
                if m.get("edges") or m.get("idea"):
                    said += self.tell(*(m.get("edges") or []), *(m.get("readings") or []), *(["idea(%s,%s)" % tuple(m["idea"])] if m.get("idea") else []))
        return done, said

    def tell(self, *atoms):
        new, _ = self.onto.beat(*atoms)
        self.log.append(f"ontology <- {', '.join(atoms)} -> {', '.join(new) or '-'}")
        return new

    def ask(self, role, verb, kitchen_readings=(), onto_readings=()):
        if verb in B["own"]:
            return ("own",) + self.carry(B["own"][verb]["cmd"], kitchen_readings)
        o = B["offers"][verb]
        new = self.tell(f"asked({o['deed']},{o['class']})", f"asker({role})", *onto_readings)
        act = f"({o['deed']},{o['class']})"
        if "turned_away" + act in new:
            return "turned away", False, new
        if "doubt" + act in new:
            return "held, doubted", False, new
        if "go" + act in new or ("held" + act in new and "weigh" + act in new):
            how = "went ahead" if "go" + act in new else "held, nothing against it"
            return (how,) + self.carry(o["cmd"], kitchen_readings)
        return "not carried out", False, new

    def hers(self, proposal, kitchen_readings=()):
        """Her own proposal on one of the kitchen's classes, carried out by the verb that offers it."""
        d, k = re.match(r"propose\((\w+),(\w+)\)", proposal).groups()
        for verb, o in B["offers"].items():
            if o["deed"] == d and o["class"] == k:
                return self.carry(o["cmd"], kitchen_readings)
        return False, []


def bridge():
    print("== 1. the bridge")
    bwd, pred = C.schema(ONTO)
    got, _ = C.extents(ONTO, C.ORDER, ["applying", "milding", "lastingly", "binds", "hints"], bwd)
    classes = re.search(r"type class \{([^}]*)\}", open(os.path.join(ONTO, "classes", "facts.llp")).read()).group(1).split()
    src = open(os.path.join(HERE, "kitchen.llp")).read()
    verbs = re.search(r"type verb \{([^}]*)\}", src).group(1).split()
    preds = set(re.findall(r"(?m)^pred (\w+)", src))
    onto = open(os.path.join(ONTO, "ontology.llp")).read()
    say(B["ontology"] == " ".join(re.search(r"catalog (\w+) (\d+)\.", onto).groups()), f"it speaks {B['ontology']}, as this ontology is")
    for name, c in B["concepts"].items():
        say(c["class"] in classes and ((c["match"],) in got["binds"] or (c["match"],) in got["hints"]), f"concept {name}: {c['match']} match to {c['class']}")
    usable = {c["class"] for c in B["concepts"].values() if (c["match"],) in got["binds"]}
    for verb, o in B["offers"].items():
        mark = "mild" if (o["deed"], o["class"]) in got["milding"] else "lasting" if (o["deed"], o["class"]) in got["lastingly"] else None
        say((o["deed"], o["class"]) in got["applying"] and mark and o["cmd"] in verbs and o["class"] in usable,
            f"{verb}: {o['deed']} {o['class']} ({mark}: {'held and weighed' if mark == 'lasting' else 'goes ahead'})")
    for verb, o in B["own"].items():
        say(o["cmd"] in verbs and o.get("effects") == "state", f"{verb}: its own, easily taken back")
    say(set(verbs) == {o["cmd"] for o in list(B["offers"].values()) + list(B["own"].values())}, "every verb of the kitchen is offered or its own")
    for r, m in B["reports"].items():
        atoms = (m.get("edges") or []) + (m.get("readings") or [])
        say(r in preds and all(a.split("(")[0] in pred for a in atoms), f"report {r}: {', '.join(atoms) or 'nothing for her'}" + (f"; idea {m['idea']}" if m.get("idea") else ""))
    lasting = [v for v, o in B["offers"].items() if (o["deed"], o["class"]) in got["lastingly"]]
    print(f"  held for a second look: {', '.join(lasting)}")


def evening():
    print("\n== 2. an evening, across the two programs")
    l = Link()
    how, done, said = l.ask("owner", "COOK", ["lacking_some"], ["part(day)"])
    say(how == "held, nothing against it" and not done and "propose(add,entry)" in said, "the owner asks to cook, an ingredient is missing: refused, and she proposes to add it to the list", ", ".join(said))
    how, done, said = l.ask("guest", "STOP")
    say(how == "held, doubted" and not done, "a guest asks to stop what is not under way: nothing happens", how)
    how, done, said = l.ask("owner", "COOK", ["laid_out", "supplies"], ["part(day)"])
    say(how == "held, nothing against it" and done and l.onto.state["going(cooking)"] == 1 and l.kitchen.state["tools_held"] == 1, "the owner asks again, everything is there: held, weighed, begun; she knows cooking goes on")
    how, done, said = l.ask("owner", "NEXT", ["laid_out", "step_is(work)"])
    say(how == "own" and done, "next step: the kitchen's own verb, she is not asked")
    how, done, said = l.ask("owner", "NEXT", ["laid_out", "step_is(wait)"])
    say(done and "propose(begin,timer)" in said, "a step that waits: she proposes a timer (the host keeps which cooking waits on it)", ", ".join(said))
    said = l.tell("became(presence,here,low)", "at(cooking,here)")
    say("propose(pause,cooking)" in said, "everybody leaves: she proposes to pause the cooking", ", ".join(said))
    done, _ = l.hers("propose(pause,cooking)", ["laid_out"])
    say(not done and l.kitchen.state["waiting"] == 1, "the kitchen refuses: it waits anyway (her proposal is not a command)")
    said = l.tell("over_for(cooking)")
    say(said == ["propose(resume,cooking)"], "the timer is over: she proposes to go on", ", ".join(said))
    done, _ = l.hers("propose(resume,cooking)", ["laid_out"])
    say(done and l.kitchen.state["under_way"] == 1, "the kitchen goes on")
    said = l.tell("became(freshness,here,low)", "at(cooking,here)")
    say("propose(begin,airing)" in said, "the air gets stale from the cooking: she proposes airing (humidity is the home's domain's)", ", ".join(x for x in said if x.startswith("propose")))
    how, done, said = l.ask("guest", "STOP")
    say(how == "held, doubted" and not done, "a guest asks to stop the cooking: fresh consent required", how)
    how, done, said = l.ask("owner", "STOP")
    say(how == "held, nothing against it" and done, "the owner asks to stop the cooking: held, weighed, stopped", how)
    how, done, said = l.ask("owner", "NEXT", ["laid_out", "step_is(last)"])
    say(not done, "next after the stop: refused")
    say(l.onto.state["going(cooking)"] == 0 and l.kitchen.state["potential"] == 1 and l.kitchen.state["tools_free"] == 1 and l.kitchen.state["supplies"] == 0,
        "at the end: she knows nothing is cooking; the kitchen is free, its tools back, its supplies used")
    if "-v" in sys.argv:
        print("\n".join("    " + x for x in l.log))


if __name__ == "__main__":
    bridge()
    evening()
    print("\n" + ("ALL PASS" if OK else "SOME FAIL"))
    sys.exit(0 if OK else 1)
