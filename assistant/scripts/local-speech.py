"""Read one UTF-8 utterance from stdin and write a local WAV without playing it."""
import json
import sys
import wave
from pathlib import Path

import onnxruntime
from piper_tts import PiperConfig, PiperVoice, SynthesisConfig

model, output = map(Path, sys.argv[1:])
# ONNX defaults to a spinning worker per physical core. Two concurrent phrases
# should leave CPU for search, the browser and the assistant's other workers.
options = onnxruntime.SessionOptions()
options.intra_op_num_threads = 2
options.add_session_config_entry("session.intra_op.allow_spinning", "0")
voice = PiperVoice(
    config=PiperConfig.from_dict(json.loads(Path(str(model) + ".json").read_text("utf-8"))),
    session=onnxruntime.InferenceSession(str(model), sess_options=options,
                                        providers=["CPUExecutionProvider"]),
)
text = sys.stdin.buffer.read().decode("utf-8")
# В сводках выравниваем длительность слогов и отделяем предложения
# более заметной паузой. Высоту голоса задаёт сама модель.
synthesis = SynthesisConfig(sentence_silence=0.14)
if model.name == "ru_RU-denis-medium.onnx":
    synthesis = SynthesisConfig(length_scale=0.94, noise_scale=0.44, noise_w_scale=0.24,
                                sentence_silence=0.23, volume=0.92)
with wave.open(str(output), "wb") as stream:
    voice.synthesize_wav(text, stream, syn_config=synthesis)
