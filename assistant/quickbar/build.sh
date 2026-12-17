#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
root="$(pwd -P)"
dest="$root/../state/runtime"
bundle="$dest/AssistantBar.app"
mkdir -p "$dest"
tmp=$(mktemp -d "$dest/quick-build.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT
app="$tmp/AssistantBar.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
vad=ggml-silero-v6.2.0.bin
revision=9ffd54a1e1ee413ddf265af9913beaf518d1639b
digest=2aa269b785eeb53a82983a20501ddf7c1d9c48e33ab63a41391ac6c9f7fb6987
mkdir -p "$dest/speech-models"
if [[ ! -f "$dest/speech-models/$vad" ]]; then
  curl -qfsSL --retry 2 --max-time 60 "https://huggingface.co/ggml-org/whisper-vad/resolve/$revision/$vad" -o "$tmp/$vad"
  echo "$digest  $tmp/$vad" | shasum -a 256 -c -
  mv "$tmp/$vad" "$dest/speech-models/$vad"
fi
echo "$digest  $dest/speech-models/$vad" | shasum -a 256 -c -
cp "$dest/speech-models/$vad" Silero-LICENSE "$app/Contents/Resources/"
prefix=/opt/homebrew/opt
# Local Chatzone OCR. Keep the command and language data independent of TESSDATA_PREFIX.
ocr=rus.traineddata
ocr_digest=e16e5e036cce1d9ec2b00063cf8b54472625b9e14d893a169e2b0dedeb4df225
if [[ ! -f "$dest/speech-models/$ocr" ]]; then
  curl -qfsSL --retry 2 --max-time 60 "https://raw.githubusercontent.com/tesseract-ocr/tessdata_fast/4.1.0/$ocr" -o "$tmp/$ocr"
  echo "$ocr_digest  $tmp/$ocr" | shasum -a 256 -c -
  mv "$tmp/$ocr" "$dest/speech-models/$ocr"
fi
echo "$ocr_digest  $dest/speech-models/$ocr" | shasum -a 256 -c -
test -x "$prefix/tesseract/bin/tesseract" || { echo "Установите tesseract из Homebrew" >&2; exit 1; }
cp "$dest/speech-models/$ocr" "$prefix/tesseract/share/tessdata/eng.traineddata" Tesseract-LICENSE "$app/Contents/Resources/"
ggml="$prefix/ggml"
whisper="$prefix/whisper.cpp"
test -r "$whisper/include/whisper.h" && test -d "$ggml/libexec" || {
  echo "Нужны whisper.cpp и ggml из Homebrew для Apple Silicon" >&2
  exit 1
}
clang -target arm64-apple-macos26 -O2 -Wall -I"$whisper/include" -I"$ggml/include" \
    -DGGML_DIRECTORY="\"$ggml/libexec\"" -c VoiceBridge.c -o "$tmp/VoiceBridge.o"
swiftc -swift-version 5 -target arm64-apple-macos26 -O -whole-module-optimization \
    -import-objc-header VoiceBridge.h -L"$ggml/lib" -lggml -L"$whisper/lib" -lwhisper \
    *.swift "$tmp/VoiceBridge.o" -o "$app/Contents/MacOS/AssistantBar"
cp Info.plist "$app/Contents/"
plutil -lint "$app/Contents/Info.plist"
codesign -s - --force --identifier local.assistant.quickbar "$app"
codesign --verify "$app"
if [[ "${1:-}" = "--stage" ]]; then
  bundle="$dest/AssistantBar-test.app"
fi
if [[ -d "$bundle" ]]; then
  mv "$bundle" "$tmp/previous.app"
fi
mv "$app" "$bundle" || {
  if [[ -d "$tmp/previous.app" ]]; then mv "$tmp/previous.app" "$bundle"; fi
  exit 1
}
echo "$bundle"
