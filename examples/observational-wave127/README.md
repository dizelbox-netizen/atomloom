# Finite observational model evidence

Open formula.loom or formula.json in Workspace with input.json. These synthetic inputs expose eleven separate finite diagnostics: worst-case potential outcomes, selected-outcome tails, declared binary IV/mediation mechanisms, group-time contrasts, overlap weights, joint-outcome bounds, exact candidate assignment acceptance, placebo ratios and confounding sensitivity. Model assumptions and unsupported inference are explicit. No real treatment decisions or data access.

Run independent source reference `python3 check.py --oracle-only`. After approved registration/build, `python3 check.py /path/to/atomloom` checks both DSLs, exact outputs and refusals. Expected JSON is independent oracle, not recorded native output. Contracts: ../../docs/observational-wave127.md.
