import type { ReactNode } from "react";
import type { Catalog, Draft } from "../formulaEditor";
import type { Plan } from "../loom";
import FormulaMap from "./FormulaMap";

export default function CompiledPlan({ draft, plan, catalog, children }: {
  draft: Draft; plan: Plan; catalog?: Catalog; children?: ReactNode;
}) {
  return <section className="flow-trial space-y-2" aria-label="План AtomLoom">
    <strong>План проверен · шагов {plan.nodes.length}</strong>
    <p>AtomLoom проверил типы входов и связи. Шаги не запускались.</p>
    {children}
    <details><summary>Все шаги и зависимости</summary>
      <p className="text-muted break-all">Хеш плана · {plan.hash}</p>
      <FormulaMap catalog={catalog} doc={draft.document} presentation={draft.presentation} plan={plan}/>
    </details>
  </section>;
}
