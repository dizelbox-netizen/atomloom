# Workforce queue assignment research

Compare explicitly proposed staffing pools on one ordered, artificial
task queue, under normal and stress availability/cost matrices. The
stock exact worker-shift roster solver assigns each task a single
eligible worker subject to that worker's scenario-specific maximum
number of tasks and the rule that adjacent queue positions must have
different workers. This is an intentionally limited discrete assignment
model, not a real work schedule, employment decision, time or labor-law
calculation, or instruction to launch any agent.

[Open the laboratory](../examples/workforce-queue-tradeoff-lab/README.md)
with a single authored bundle, equivalent portable JSON, five editable
Studio Workspaces and an independent direct enumeration checker.

All candidate inputs and costs are synthetic, not real people, employee
data, work queues, salaries or measured productivity. No connectors,
workers, services or messages are contacted. The review shortlist is
a bounded analysis of alternative staffing pools, not a decision to
hire a person, distribute work, change access, or execute a task.

Normal and stress rosters are independently optimized: **recourse is
assumed**, i.e. one may choose a different assignment after learning the
scenario. The worst cost is the larger of the two minimum scenario
costs. It is not the worst loss of a single fixed schedule, a probabilistic
risk measure, or a guarantee of feasible assignment in unmodeled
conditions. A candidate with either incomplete scenario remains
explicitly infeasible; the respective unassigned queue is preserved
in full instead of inventing a partial plan.
