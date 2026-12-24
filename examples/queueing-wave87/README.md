# Editable queueing and network calculus lab

This synthetic finite laboratory calculates stationary and absorbing birth–death models, finite-source blocking, M/G/1 means, a multi-server queue with patience/capacity, processor sharing, network curve algebra and packet round robin. The 11 operations and two typed getters are visible; envelope and convolution feed a separate curve-deviation step. All inputs and outputs are structured JSON. No external services, real traffic, predictive or latency guarantees.

After native validation, manually run either `atomloom run formula.json --input input.json` or `atomloom run-text formula.loom --input input.json`. Independent checker `python3 check.py --oracle-only` passed 147 references and exact fixture; native 147/11 still pending. See [contracts](../../docs/queueing-wave87.md).
