# Owner-local project storage in AtomLoom Studio (Unix prototype)

This is the existing native Go Studio with an optional additional **Хранилища** section and a separate opt-in storage endpoint. The ordinary Studio command and ordinary atom registry remain unchanged; the five effect atoms are not silently added to the stock pure catalog. No externally accessible storage route, browser-provided filesystem path, unattended effect, or user data is included.

## Explicit local startup

Prepare two **existing**, disjoint owner-selected absolute directories; the server registry directory must be private (0700). Keep data outside the source/release package. If the project root is in a Git checkout, the owner should explicitly exclude its `data/` from Git before use. Example below uses only synthetic paths; substitute your approved local absolute paths. The project data directory is created only by the explicit create flag; existing unrelated data is not adopted.

```sh
atomloom studio --project-storage --addr 127.0.0.1:7072 \
  --project-root /approved/synthetic/project \
  --registry-root /approved/private/server-registry \
  --owner local-owner --label "Research Lab" \
  --init-registry --create-project-data --register-project \
  --grant project_data.create@1.0.0:dataset \
  --grant project_data.read@1.0.0:dataset \
  --grant project_data.stat@1.0.0:dataset \
  --grant project_data.list@1.0.0: \
  --grant project_data.replace_cas@1.0.0:dataset
```

The native command starts the existing Studio on the explicit numeric loopback address, with the added navigation item. It prints the opaque project ID and temporary random startup token to the owner's local console only. Keep the token secret: do not redirect this console output to a shared log, put it in URLs or expose the listener through a LAN gateway/reverse proxy. In **Хранилища**, manually enter the token and select **Подключиться**. The token remains in the page's memory/input only; no cookies/localStorage, automatic connection or automatic effect. The actual route validates direct numeric loopback peer, exact Host and same Origin, bearer token, bounded closed request, and the owner association. The startup grants bind precise atom version and logical name. The list grant has an empty name. There is no HTTP route for creating/mounting a project or a grant.

Restart with the same two approved roots, same owner, same exact project ID, and explicitly selected grants. Omit the three initialization/registration flags and the label; add `--project-id <opaque-id>` from the initial console. The durable registry binds the same directory identities and marker; absent or replacement data refuses rather than creating a new store. Metadata can be stale when offline; actual online inspection reads current metadata. Startup rehydration updates the explicit last-known snapshot. Merely viewing the registry never changes either store. No automatic recovery of a missing project.

## One explicit formula effect at a time

Select an allowed operation and **Создать черновик**. The editable flat JSON formula consists of exactly one visible versioned storage atom with direct typed input references, fixed step ID `storage` and output `result`. All five exact effect operations are available through host grants: create-only, read, stat, list, compare-and-swap replacement. The JSON must contain the exact input port set and types: `prior_revision` is signed int64, not a floating point number; prior SHA-256 and revision are both required for CAS. JSON content is the actual saved original string. A stale CAS returns a `stale` receipt without modifying the object. No delete or implicit overwrite.

Choose **Проверить формулу (без запуска)** to compile against the host-bound atom descriptors. Inspect returns the real plan graph and exact SHA-256 pins of the authored formula and input string, and the real plan pin. It performs no effect, no object payload read, no intent reservation. Editing either byte string invalidates the review. **Выполнить проверенную формулу** explicitly confirms one effect; native server revalidates exact pins, permission and current bound plan before constructing the Guard and invoking the actual transaction. The resulting raw JSON is displayed without numeric reserialization. Browser response carries real stock Guard event/receipt identity and actual atom output. If an execution reply is lost, do not infer no change; preserve the operation ID and exact formula/input and reconcile via history or replay. Reuse of the same operation ID with the same write returns the saved provider receipt/object revision; differing effects/arguments with that ID refuse. Read operations are re-evaluated. Stock administrative state revision may change on Guard replay; no claim of byte-identical metadata journal on replay.

The registry list/inspect/history returns only scoped metadata; no arbitrary paths, credentials, content or input digest. Actual read content is available only through a separately granted explicit read formula. Operation ID and plan pins are not secret or external provenance proofs. This prototype has only a single effect per formula; there is no cross-step atomicity or arbitrary mixed pure/effect execution. Higher-order formulas require a separate reviewed boundary. Lab input dataset freeze/resolver is not connected yet; it must require exact project ID, object name, revision and digest (or explicit refusal, never silently latest). Current storage retains only latest content, not historical payloads.

Unix prototype assumes stable owner-controlled storage and trusted ancestors, not a malicious same-owner concurrent race/ACL defense. Windows unsupported; compile-only stub is not a Windows durability test. Project data and registry live outside release/source. Native Windows upgrade/rollback and preservation tests are required before any data-preservation guarantee.

Actual verification on isolated Mac source: native loopback lifecycle with stock plan/compiler/Guard, exact pin and permission refusal, create/read/stat/list/CAS/stale/replay, foreign peer, explicit metadata restart. Separate actual headless Chrome through the same native `atomloom studio --project-storage` entry, real navigation and two process lifetimes, no hidden storage calls on reload, zero external requests/page errors. No live user project, real credentials, or remote data exercised.

V2 also checks physical ancestor identity in both directions before initializing either directory, and before local registration, rehydration or obtaining a mounted project. Lexically different names on a case-insensitive filesystem cannot hide a nested or identical root. Unreadable or changed roots fail closed; the existing stable trusted-owner assumption remains.
