# Editable raster mask lab

On a tiny synthetic integer document grid, Otsu selects an explicit two-class
threshold; a vertical structuring element dilates the foreground, enclosed
background holes are filled, and one shared Boolean mask feeds exact
distance witnesses, boundary loops, thinning and translation comparison.
Two explicit array-extraction atoms expose the intermediate grid contracts.
The same original integer grid feeds rectangular sums, label adjacency and
signed 2D convolution on independent branches. Every algorithm is an ordinary
catalog atom and editable in the formula; no domain-specific hidden extractor.

Inspect `formula.loom`, `formula.json`, `input.json` and `expected.json`.
With the matching CLI installed, these are pure local commands:

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /path/to/atomloom
```

The example is synthetic, not a real photograph, OCR result or map survey.
There is no network or file/image acquisition inside the formula.
See [exact contracts and bounds](../../docs/raster-mask-wave54.md).
