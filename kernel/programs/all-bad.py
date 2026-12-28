# SPDX-License-Identifier: GPL-2.0-only
# all-bad.py TEXT...   the harmful programs in one file: name (24 bytes), length (8 bytes), program
import importlib.util, os, struct, sys
s = importlib.util.spec_from_file_location("make", os.path.dirname(os.path.abspath(__file__)) + "/../core/make.py")
make = importlib.util.module_from_spec(s); s.loader.exec_module(make)
for f in sys.argv[1:]:
    p = make.build(open(f).read()); n = os.path.basename(f)[4:-4]
    sys.stdout.buffer.write(struct.pack("<24sQ", n.encode(), len(p)) + p + bytes(-len(p) % 8))
