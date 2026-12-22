# Keep a price history from saved housing cards

Open `workspace.json` in AtomLoom Studio to see one editable, pure formula.
It reuses the stock saved-card parsers unchanged. The fixture contains
fictional M2bomber and МирКвартир HTML; the formula only receives local
bytes. It does not open either site, write a registry, or change the photo
export in the existing saved-card example.

The inputs are `cards`, `captured_at`, and `state`:

- `cards` follows the [saved-card batch contract](../kirov-saved-card-batch):
  one to eight selected local HTML cards and their source-qualified IDs.
- `captured_at` is a caller-supplied nonnegative int64 time in a consistent
  unit (for example Unix milliseconds) and must be strictly later than
  `state.captured_at`. Sample times are synthetic.
- `state` contains exactly `captured_at`, `polygon`, `snapshot`, and
  `price_history`. Start only with timestamp `0`, an explicit polygon, empty
  snapshot `[]` and empty history `{}`. To continue, pass the whole
  `next_state` output as this input. There is no implicit storage or clock
  and no authentication of user-edited state or timestamps. Keep the same
  polygon within a series; start a new state to change scope.

Each retained source-qualified ID has a nonempty price series with at most
24 chronological points, exact timestamps and positive whole-ruble int64
prices. The latest history value must match the corresponding snapshot price.
An unknown ID, duplicate or out-of-order timestamp, malformed point, drift,
or a timestamp newer than the previous capture is refused. The formula
also caps the retained snapshot at 32 rows. Engine-wide byte and step bounds
apply separately; this sample does not establish maximum desktop throughput.

Only a positive observation inside the polygon can start or update a
series. A repeated price adds nothing. A changed price at the point cap
drops only the oldest recorded change. Missing or out-of-scope listings
keep their old rows and history and appear under `unobserved`, which does
not mean sold, deleted, or freshly verified.

In Studio, choose **Перенести формулу вместе со входами → Открыть файл
формулы и входов**, select `workspace.json`, then use **Инспектировать
формулу** and **Preview**. Use the ordinary JSON download to retain the
output privately. Extract its `next_state` object to a local JSON file with
an exact-integer JSON tool (such as Python's `json`), then use **Подставить
JSON из файла** with the `state` input. Load new `cards` and set the new timestamp
before the next explicit Preview. Each explicit JSON apply sends it to the
local Studio server for type checking, without executing the formula. The
ordinary download is the complete result, not a dedicated price-history export.

The checker makes three explicit handoffs and verifies identical results
from text, portable JSON, and the first-run Workspace:

```sh
python3 -I -B examples/kirov-saved-card-price-history/check.py \
  /path/to/atomloom \
  examples/kirov-saved-card-batch/kirov-saved-card-batch.workspace.json
```

To see an existing price change in a single Preview, open the
[second-capture Workspace](AtomLoom-Kirov-Second-Capture-Price-History-Workspace.json).
It pairs the same formula with hand-constructed synthetic earlier state
and a later synthetic HTML capture.

After an ordinary Preview of this exact reviewed example, Studio also
offers **Перенести next_state во вход state**. It copies only the exact
state value in the current tab, clears the old result and does not send a
request, save a file or run the formula. Supply the next capture and a
later timestamp before the next explicit Preview. The manual JSON path
remains available.

For this exact unchanged formula, an ordinary **Preview** also shows
**Изменения по сохранённым карточкам** above the raw JSON: new records,
old and new prices, and retained rows with the reason supported by this
capture. A retained row has no in-polygon current positive observation.
The table distinguishes a missing card, a card with no positive
observation, and a positive observation outside the polygon. It never
infers sale or removal. All displayed prices preserve exact integers;
the full result and state transfer are unchanged. The optional table
validates the standard saved-card fields, including retained rows without
photos. Custom fields remain available in the raw result.

### Continue in a new browser session

After **Preview**, explicitly choose **Перенести next_state во вход state**
and then **Скачать формулу и входы**. That file retains the exact state
and existing sample inputs; saving does not advance the capture time.
In a new session, import the saved Workspace, then choose **Инспектировать формулу**.
For this exact unchanged formula, open **Подставить следующий снимок**, select the
[synthetic next-capture JSON](AtomLoom-Synthetic-Kirov-Next-Capture.json), then
choose **Проверить структуру файла** and **Подставить карточки и время**.
Only those two inputs change; the saved state is preserved byte-for-byte.
The file is read locally (one to eight cards, at most 256 KiB), and its time
must be strictly later. **Preview** is a separate step and performs the
actual reconciliation. It does not overwrite the downloaded Workspace.
Applied HTML becomes part of the current inputs and future manual exports.
Manual JSON editing remains available. There is no auto-save, website access,
or crash recovery.

The [ready-to-preview synthetic follow-up](AtomLoom-Synthetic-Kirov-T2-Ready-Workspace.json)
contains hand-constructed earlier state plus the later input. The fixture expects
one source's listing to change from 3,600,001 to 3,580,001;
the other source's listing with the same numeric ID was retained at
4,200,000 and marked unobserved, and a new listing appeared at 3,690,000.
Starting from an empty state instead loses the earlier observations.


## Verify recovery of the same synthetic T2 Workspace

With the Python SDK installed, run the bounded checkpoint example:

```sh
python3 -I -B examples/kirov-saved-card-price-history/checkpoint_replay.py /absolute/path/to/atomloom examples/kirov-saved-card-price-history
```

The checker discards the reply after the parsed-card step commits.
The installed SDK then reads the exact saved revision and compares all
eight final outputs against an uninterrupted run. It prints counts only;
all state is temporary. It opens no sites, does not prove real listing
coverage, and tests a lost reply rather than a machine crash.
