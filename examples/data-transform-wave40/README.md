# Plan jobs against explicit multi-resource ticks
```loom
loom 1;
formula planned;
input slots: records;
input requests: records;
let result=records.plan_ordered_resource_tick_requests_int@1.0.0(slots=$inputs.slots,requests=$inputs.requests);
output result=$steps.result;
```
Input `{"slots":[{"resource":"cpu","tick":1,"capacity":2},{"resource":"cpu","tick":2,"capacity":2}],"requests":[{"id":"task","earliest":1,"latest":2,"duration":2,"needs":[{"resource":"cpu","amount":1}]}]}` places task on inclusive ticks 1–2 inside the private simulation. Edit and compile-text to JSON; inspect/run either DSL. `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA` verifies 150 independent synthetic cases and six refusals in both forms. No scheduling or external action.
