# Product workflows, beyond a formula editor

A useful automation should have an observable outcome. Each workflow
defines inputs, the allowed sources and actions, durable state, a result
to inspect, and an independent check. A formula describes the typed
processing; the hosting application controls permissions, schedules,
connections, retries and external side effects.

## Regional listings registry

A scan is a bounded observation of one source and one saved search
scope. Preserve the source identifier and external listing ID rather
than assuming two platforms identify the same property. Keep the
current record, first and last observation, exact price history,
the last known source reference and photo references.

- A complete scan can report that a previous listing was not seen.
  A partial or blocked scan is not evidence that anything disappeared.
- A listing is marked sold only when a trusted source explicitly confirms
  that status. Removal, expiry, a narrower query and a failed page are not
  sales. A reported price is the asking price, not a transaction price.
- A dashboard distinguishes new, changed, not seen, reappeared and
  confirmed sold. Passive references and permitted photo assets are
  separate; the offline renderer does not fetch remote images.
- A live source adapter has its own access contract: an allowed native
  integration, export or notification source, or permitted read-only
  interaction in the owner's browser. Sign-in does not establish access
  to all records or permission to bypass restrictions. Stop a collection
  on access challenges; don't turn them into apparently complete scans.

The column-mapping form ([recipe](../examples/listing-recipe/recipe.json))
compiles a preview formula from explicit field choices without manual
formula syntax. The [HTML workflow formula](../examples/listings-html-workflow/flow.loom.json)
extracts nested fields per card, converts exact amounts, then reconciles
a captured snapshot as one formula. The saved HTML layout profile ([local fixture check](../examples/listing-html-profile/smoke.py)) lets the operator choose a reviewed profile and scope without editing selectors. A separate [controlled HTTP test source](../examples/listing-page-capture/capture_test.go)
proves actual HTML and raster transfer, including keeping valid listing
observations when an optional thumbnail fails. These are separate from
any approved marketplace connector.

The local photo view ([test source](../examples/property-photo-preview/smoke.py)) renders
only independently pinned PNG bytes that match both a listing ID and its
reviewed image reference. The dedicated read-only page cannot load a remote
URL; a missing or stale image shows a placeholder. The ordinary registry
view and its content policy are unchanged. This is not a license to obtain
or redistribute platform photos.

To compare the price and photos of one listing across two saved captures,
open the [editable Studio formula](http://127.0.0.1:7071/#kirov-same-listing-photo-review).
Provide the same source-qualified listing ID on both sides and an explicit
polygon. You can supply two local HTML files and two JPEGs for one Preview;
the files are not saved to the workspace or registry. For a scripted
caller, use the [locked JSON method manifest](../examples/kirov-same-listing-photo-api/app.json).
The result compares original JPEG bytes and prepared PNG bytes; it does
not infer sale, chronology or current availability.

The [local listing registry example](../examples/regional-listing-history/smoke.py)
imports five successive snapshots in separate CLI processes and keeps
the exact committed history across restarts. The
[synthetic dashboard manifest](../examples/regional-listings-board/app.json)
displays the same typed result format without reading live sources or
retrieving photos. The [CSV formula](../examples/listing-csv-workflow/flow.loom.json)
is the visible four-atom composition from a reviewed export to a state
and event update. It does not grant source access. For an existing registry,
`property-report --store DIR --app MANIFEST --lock FILE SHA256` reads the
latest committed scan and renders the approved local report in memory,
without a server, writing state, or falling back to the sample page.
An explicit `property-serve --store DIR --app MANIFEST --lock FILE SHA256
--addr 127.0.0.1:PORT` serves one read-only page from the latest committed
snapshot. Refresh after a successful separate import to see new data.
It requires the pinned, escaped stock renderer, opens no external
connection and does not provide mutation, upload or arbitrary app routes.

## An incoming merge request

An authorized host normalizes a direct message with a verifiable merge
request identity, not a magic phrase. A saved, explicitly approved rule
matches the verified sender, source, instance, project, reviewer and
target branch. The host reads current evidence and the latest revision
before evaluating eligibility. Changed revisions, unclear readiness,
and unknown prior outcomes require review or reconciliation.

The local policy formula never writes to GitLab. A live handler must have
separate authority to approve, recheck the current head at the boundary,
use revision-aware approval and reconcile previous effects by reviewer and
revision. It must not merge, change project rules, or treat externally
supplied booleans as authentication. In dry run, record the reason and
proposed action only. See [GitLab's approvals API](https://docs.gitlab.com/api/merge_request_approvals/).

The [inbox formula](../examples/mr-inbox-formula/flow.loom.json) deliberately
contains no approval effect: it extracts one unambiguous same-origin MR
link from supplied structured links, binds its project and ID to the
host-verified observation, and only then calls the eligibility atom.
Unknown, multiple or mismatched links do not yield an approval decision.

The [local review fixture](../examples/mr-review-policy/flow.loom.json)
tests a matching rule, a different sender, a changed head and a
redelivery of a previously recorded outcome. Passing only means
eligible in dry run, not that an action was authorized or performed.

## Build a research laboratory

The reusable unit is an experiment, not an isolated math operation:

1. Describe the question, candidate hypotheses and evaluation criteria.
2. Collect snapshots from approved sources. Keep their origin, acquisition
   time, scope, coverage and identified version. Missing data is a first-class
   outcome, not a negative observation.
3. Normalize the data with typed formulas; freeze the supplied variants and
   evaluation contract. Keep selection data separate from final holdout.
4. Run and compare variants under a fixed budget. Preserve failures and
   abstain on ambiguity rather than hiding it with a tie-break.
5. Verify the selected variant on independent data without re-selection.
   Inspect and publish only reviewed outputs, with no automatic activation.

The [source evidence formula](../examples/source-evidence-gate/flow.loom.json)
compares allowed origin, format, coverage and acquisition age separately
from proof of the supplied local bytes. For example, exact bytes from a
disallowed origin do not become ready, and a matching scope with missing
evidence does not become an observation. This is an intake check, not a
web search or factual provenance attestation.

The author-supplied hypothesis laboratory ([synthetic check](../examples/experiment-hypotheses/smoke.py))
now freezes selection on one declared split and evaluates only the
winner on independently committed holdout bytes. Its included failing
regime demonstrates no retrospective reselection.

The scored maintenance laboratory ([synthetic check](../examples/scored-maintenance-lab/smoke.py))
adds a separately pinned scoring formula. Two hypotheses with equal
accuracy rank differently when a missed alert costs more than a false
alarm. The chosen hypothesis fails the separately declared holdout
threshold and remains a failure.

Current primitives include backward typed synthesis, checked trace-to-draft
replay and paired locked app comparison. They operate on local fixtures and
do not by themselves discover every source, validate an arbitrary natural
language research goal or establish a trading edge. A strategy laboratory
still needs a time-aware dataset, realistic market friction and explicit
out-of-sample evaluation before reporting performance.

No work in these public examples uses corporate inputs, real account
credentials or live approvals.
