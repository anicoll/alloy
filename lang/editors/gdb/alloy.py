# gdb pretty printers for programs built with "alloyc build -g":
#
#   gdb -x lang/editors/gdb/alloy.py ./program
#
# Strings print as text and lists as their elements.
import gdb
import gdb.printing


class StringPrinter:
    def __init__(self, v):
        self.v = v

    def to_string(self):
        n = int(self.v["len"])
        if n <= 0:
            return '""'
        data = gdb.selected_inferior().read_memory(int(self.v["ptr"]), min(n, 4096))
        text = bytes(data).decode("utf-8", "replace")
        escaped = text.replace("\\", "\\\\").replace('"', '\\"').replace("\n", "\\n").replace("\t", "\\t")
        return '"%s"%s' % (escaped, "..." if n > 4096 else "")


class ListPrinter:
    def __init__(self, v):
        self.v = v

    def to_string(self):
        return "%s of length %d" % (self.v.type.name, int(self.v["len"]))

    def children(self):
        p = self.v["ptr"]
        for i in range(min(int(self.v["len"]), 1000)):
            yield "[%d]" % i, (p + i).dereference()

    def display_hint(self):
        return "array"


def lookup(v):
    name = v.type.strip_typedefs().name or ""
    if name in ("string", "&string"):
        return StringPrinter(v)
    if name.startswith("[]") or name.startswith("&[]"):
        return ListPrinter(v)
    return None


gdb.pretty_printers.append(lookup)
