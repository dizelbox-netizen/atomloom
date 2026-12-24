# Editable finite codec laboratory
Fourteen visible typed steps: assign prefix codes, encode/decode five finite representations and extract actual LZ tokens/size and MTF ranks. Decode branches receive the corresponding encoded outputs, not stand-ins. Exact synthetic bytes and signed integer extremes. No external data or actual audio.
After native validation:
```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py --oracle-only
```
Oracle-only 125 positive references and the complete 14-step fixture passed; native pending. [Full contracts](../../docs/codec-wave94.md).
