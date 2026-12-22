#!/usr/bin/env bash
# Установка на этом компьютере. Для чтения через Piper сеть больше не нужна.
set -euo pipefail
cd "$(dirname "$0")/.."
runtime="${ASSISTANT_STATE_DIR:-$PWD/state}/runtime"
models="${ASSISTANT_STATE_DIR:-$PWD/state}/models/speech"
venv="$runtime/tts-venv"
piper_package='piper-tts==1.9.1'
edge_package='edge-tts==7.4.2'

# The updater builds a replacement in a private staging profile. Never enter
# the model installer or let uv download a Python interpreter during repair.
if [[ "$#" -eq 1 && "$1" == --offline-runtime ]]; then
    if [[ -e "$venv" || -L "$venv" ]]; then
        echo "Для восстановления нужен пустой временный каталог." >&2
        exit 1
    fi
    uv --no-config --offline venv --no-project --no-python-downloads --relocatable --python 3.11 "$venv"
    install=(uv --no-config --offline pip install --no-python-downloads --no-build --python "$venv/bin/python")
    # A missing optional Edge wheel must not prevent local synthesis.
    "${install[@]}" "$piper_package" "$edge_package" || "${install[@]}" "$piper_package"
    exit 0
fi
if [[ "$#" -ne 0 ]]; then
    echo "Использование: bash scripts/install-speech.sh [--offline-runtime]" >&2
    exit 2
fi
mkdir -p "$models"

if [[ ! -x "$venv/bin/python" ]]; then
    uv --no-config venv --python 3.11 "$venv"
fi
if ! "$venv/bin/python" - <<'PY'
from importlib.metadata import version, PackageNotFoundError
try:
    ok = version("piper-tts") == "1.9.1" and version("edge-tts") == "7.4.2"
except PackageNotFoundError:
    ok = False
raise SystemExit(0 if ok else 1)
PY
then
    uv --no-config pip install --python "$venv/bin/python" "$piper_package" "$edge_package"
fi

stage="$(mktemp -d "$models/.install.XXXXXXXX")"
trap 'rm -rf "$stage"' EXIT
source_url="https://huggingface.co/rhasspy/piper-voices/resolve/main/ru/ru_RU/dmitri/medium"
install_model_file() {
    local filename="$1" checksum="$2" source_name="$1"
    if [ "$#" -eq 3 ]; then source_name="$3"; fi
    if [[ -f "$models/$filename" ]] && [[ "$(shasum -a 256 "$models/$filename" | cut -d' ' -f1)" = "$checksum" ]]; then
        return
    fi
    curl -fSL --retry 3 --connect-timeout 15 --max-time 600 "$source_url/$source_name" -o "$stage/$filename"
    if [[ "$(shasum -a 256 "$stage/$filename" | cut -d' ' -f1)" != "$checksum" ]]; then
        echo "Не совпала контрольная сумма файла $filename" >&2
        exit 1
    fi
    mv -f "$stage/$filename" "$models/$filename"
}

install_model_file MODEL_CARD 4da875aca6642bd96f0327705e874cbbcc44bc1790ee1d08b3fc0eb266523e5d
install_model_file ru_RU-dmitri-medium.onnx.json c3741c9c1558fc38e902fd80d39155c32a7d019d7d17e3a43eac66b7bd3fbe09
install_model_file ru_RU-dmitri-medium.onnx 9ed9941bac7373f2ec1be36627e0e71a349a59ca5522d4363fd50701db05193a
source_url="https://huggingface.co/rhasspy/piper-voices/resolve/main/ru/ru_RU/irina/medium"
install_model_file MODEL_CARD.irina 7c600e11a097c8a4ef23d37cdc3b728133b78bbe97cd832b218e832e9b438cdd MODEL_CARD
install_model_file ru_RU-irina-medium.onnx.json f525573fbc96f2f8c07cb4a1299496bd1aee3b807c81a27f408a6a282310491f
install_model_file ru_RU-irina-medium.onnx 4b728cb782e535c3042df35a7f29c08a720e72ceb3ad681d5bc786db4011fadd

source_url="https://huggingface.co/rhasspy/piper-voices/resolve/main/ru/ru_RU/denis/medium"
install_model_file MODEL_CARD.denis 917110d5056810771fd3daea2644bbadf1341816b7631f2043b33be245903432 MODEL_CARD
install_model_file ru_RU-denis-medium.onnx.json 5891b94580ae739a8cdc5d17591db6800333f85164d13599aca893883d99b9eb
install_model_file ru_RU-denis-medium.onnx 879bc365cb14d1380e3f5ed6044162ccf54c99f6161871569b7f830aec3ce841

for voice in dmitri irina denis; do
    printf '%s' 'Проверка голоса.' | "$venv/bin/python" scripts/local-speech.py "$models/ru_RU-$voice-medium.onnx" "$stage/check.wav"
    [[ "$(wc -c < "$stage/check.wav")" -gt 44 ]]
done
echo "Проверены три локальных голоса. Сведения о моделях в $models/MODEL_CARD*"
