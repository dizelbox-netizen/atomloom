#!/usr/bin/env python3
"""Report or apply the local migration. The apply mode checks that the local server is stopped."""
import argparse
import os
import socket
import sys
from pathlib import Path

root = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(root))
from server import data_layout

parser = argparse.ArgumentParser(description="Единое хранилище данных ассистента")
parser.add_argument("--apply", action="store_true", help="перенести данные по проверенному списку")
options = parser.parse_args()
state = Path(os.environ.get("ASSISTANT_STATE_DIR") or root / "state").resolve()
if state != (root / "state").resolve():
    parser.error("Перенос относится только к основной установке. Снимите ASSISTANT_STATE_DIR.")
if options.apply:
    with socket.socket() as probe:
        if probe.connect_ex(("127.0.0.1", 8700)) == 0:
            parser.error("Сначала остановите сервер ассистента и фоновые процессы записи.")
for operation, src, dst in data_layout.migrate(root, apply=options.apply):
    print(operation, src.relative_to(root), "→", dst.relative_to(root))
print("Каталог данных", state)
