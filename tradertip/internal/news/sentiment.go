// Тональность новостей — офлайн-лексикон финансовой тематики на русском и английском
// (без внешних NLP-API): позитивные и негативные слова с весами, скор = (сумма позитива −
// сумма негатива) / длина текста, результат в [-1, 1]. Позитив → положительный вклад,
// негатив → отрицательный, отсутствие маркеров → нейтрально (0).
package news

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// sentimentWord — слово-маркер с направлением (+1 позитив, −1 негатив).
type sentimentWord struct {
	text string
	dir  float64
}

// sentimentLexicon — словарь маркеров (нижний регистр, без знаков препинания).
var sentimentLexicon = buildLexicon(
	// позитивные финансовые маркеры
	"+рост", "+рос", "+растёт", "+растут", "+вырос", "+выросла", "+подорожал",
	"+прибыль", "+доход", "+выручка", "+дивиденд", "+рекорд", "+успех", "+улучшен", "+устойчив",
	"+выиграл", "+контракт", "+прогноз повыш", "+win", "+profit", "+growth", "+record", "+surge",
	"+gain", "+boost", "+rally", "+beat", "+upgrade", "+recovery", "+strong", "+positive",
	// негативные финансовые маркеры
	"-падени", "-упал", "-падает", "-падают", "-обвал", "-подешевел", "-дешевеет",
	"-убыток", "-потеря", "-дефолт", "-банкрот", "-санкци", "-штраф", "-расследован",
	"-судеб", "-кризис", "-риск", "-снижен", "-снизи", "-снижени", "-сократи", "-долг",
	"-отзыв", "-предупрежден", "-сбой", "-авария", "-катастроф", "-инфляци",
	"-loss", "-down", "-decline", "-plunge", "-drop", "-fall", "-downgrade", "-bankrupt",
	"-default", "-sanction", "-lawsuit", "-fraud", "-risk", "-weak", "-negative", "-crisis",
)

// buildLexicon собирает словарь из строк вида "+слово"/"-слово".
func buildLexicon(entries ...string) map[string]float64 {
	lex := make(map[string]float64, len(entries))
	for _, e := range entries {
		if len(e) < 2 {
			continue
		}
		dir := 1.0
		if e[0] == '-' {
			dir = -1.0
		}
		lex[strings.ToLower(e[1:])] = dir
	}
	return lex
}

// rxWord выделяет слова (буквы/цифры, включая кириллицу и дефисы внутри слова).
var rxWord = regexp.MustCompile(`[а-яёa-z0-9-]+`)

// sentiment считает тональность текста в [-1, 1]: (позитив−негатив)/число слов.
func sentiment(text string) float64 {
	words := rxWord.FindAllString(strings.ToLower(text), -1)
	if len(words) == 0 {
		return 0
	}
	var score float64
	for _, w := range words {
		score += sentimentOfWord(w)
	}
	v := score / float64(len(words))
	if v > 1 {
		v = 1
	} else if v < -1 {
		v = -1
	}
	return v
}

// sentimentOfWord возвращает вес маркера по слову: точное совпадение ключа либо
// слово, начинающееся с ключа-стема (например «снизил» → «снизи», «падение» → «падени»).
// Префиксный матч применяется только к достаточно ДЛИННЫМ стемам (>=4 буквы, считая
// руны — кириллица занимает 2 байта на символ), чтобы короткие шумные корни не цепляли
// чужие слова: например «+рос» не должен давать ложный позитив по «российский рынок»
// (Россия — это не рост), а собственно «рост»/«вырос»/«выросла» совпадают точными
// ключами лексикона.
func sentimentOfWord(w string) float64 {
	if d, ok := sentimentLexicon[w]; ok {
		return d
	}
	for k, d := range sentimentLexicon {
		if utf8.RuneCountInString(k) >= 4 && strings.HasPrefix(w, k) {
			return d
		}
	}
	return 0
}

// clamp ограничивает значение диапазоном [lo, hi].
func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
