// speech.js — произношение через Web Speech API (локальный TTS браузера)
let voices = [];

function refreshVoices() {
  voices = speechSynthesis.getVoices().filter(v => v.lang && v.lang.toLowerCase().startsWith('en'));
}
if ('speechSynthesis' in window) {
  refreshVoices();
  speechSynthesis.addEventListener('voiceschanged', refreshVoices);
}

export function speechAvailable() {
  return 'speechSynthesis' in window;
}

function pickVoice(preferredName) {
  if (preferredName) {
    const v = voices.find(v => v.name === preferredName);
    if (v) return v;
  }
  // Приоритет: en-GB/en-US женские «натуральные» системные голоса
  return (
    voices.find(v => /samantha|serena|karen|daniel|google uk english female/i.test(v.name)) ||
    voices.find(v => /google us english|siri/i.test(v.name)) ||
    voices.find(v => v.lang.toLowerCase().startsWith('en-us')) ||
    voices.find(v => v.lang.toLowerCase().startsWith('en-gb')) ||
    voices[0]
  );
}

export function speak(text, { rate = 0.95, voiceName = '' } = {}) {
  if (!speechAvailable() || !text) return;
  speechSynthesis.cancel();
  const u = new SpeechSynthesisUtterance(text);
  const v = pickVoice(voiceName);
  if (v) u.voice = v;
  u.lang = v ? v.lang : 'en-US';
  u.rate = rate;
  u.pitch = 1;
  speechSynthesis.speak(u);
}

export function listVoices() {
  refreshVoices();
  return voices.map(v => ({ name: v.name, lang: v.lang }));
}
