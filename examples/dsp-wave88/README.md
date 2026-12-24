# Finite sensor array DSP laboratory

The editable JSON/text formula contains 11 independent stock atom branches operating on synthetic integer sample arrays. Inspect each state and numerical output:

- streaming FIR output [1/2,3/2,5/2], IIR output [1,5/2,9/4] with next output history 9/4;
- zero-inserting polyphase resample, reversible two-level 5/3 packed values [3,5,0,3,4] with active prefixes [5,3];
- lag-aligned centered correlations with explicit signs and overlap sizes, exact response magnitude squared2 and group delay1/2;
- Wiener-Hopf model coefficients [7/15,2/15], modeled minimum MSE29/15;
- deconvolution reconstructs [1,2], exact zero residual; forward-backward output [3/2,2,2];
- quantizer final error0 and cumulative sum preserved.

With stock binary from containing source:
```sh
atomloom run examples/dsp-wave88/formula.json --input examples/dsp-wave88/input.json
atomloom run-text examples/dsp-wave88/formula.loom --input examples/dsp-wave88/input.json
python3 examples/dsp-wave88/check.py /absolute/path/to/atomloom <sha256>
```
Edit and inspect in Studio. Mathematical sensor arrays only, no sound or external systems. [Full contracts](../../docs/dsp-wave88.md).
