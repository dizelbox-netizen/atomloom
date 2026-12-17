import Foundation

extension Intent {
    // Fallback only for local, read-only cards. No guessing button names, task text or search terms.
    private static let spokenCards: [(Intent, [String])] = [
        (.tasks, ["задачи","текущие задачи","активные задачи","задачи в работе"]),
        (.results,["результаты","последние результаты","результаты работы"]),
        (.agents,["агентов","агенты"]), (.inbox,["входящие","почту"]),
        (.queue,["очередь","диагностику","состояние очереди"]),
        (.home,["главную","главную страницу","главная страница","сводку"]),
        (.duty,["дежурство"]), (.search(""),["поиск"]),
        (.mail,["новые письма"])
    ]
    private static func letters(_ s: String) -> [Character] {
        Array(s.lowercased().replacingOccurrences(of:"ё",with:"е").filter(\.isLetter))
    }
    private static let examples: [(Intent,[[Character]])] = {
        var groups = spokenCards.map { kind, nouns in
            (kind,nouns.flatMap { noun in ["открой","покажи","покажите","открыть"].map { letters($0+noun) } })
        }
        groups.append((.tasks,["что в работе","сколько задач в работе"].map(letters)))
        groups.append((.mail,["есть ли новые письма","сколько новых писем"].map(letters)))
        return groups
    }()
    private static func distance(_ a: [Character], _ b: [Character]) -> Int {
        var prev = Array(0...b.count)
        for (i, c) in a.enumerated() {
            var cur = [i+1]
            for (j,d) in b.enumerated() {
                cur.append(min(cur[j]+1,prev[j+1]+1,prev[j]+(c == d ? 0 : 1)))
            }
            prev = cur
        }
        return prev[b.count]
    }
    static func spoken(_ phrase: String) -> Intent {
        let exact = parse(phrase)
        guard exact == .unknown, phrase.count < 42 else { return exact }
        let key = letters(phrase)
        let words = phrase.lowercased().split(whereSeparator: { !$0.isLetter })
        guard (9...32).contains(key.count), !words.contains("не"),
              words.count <= 5, !phrase.contains(where:\.isNumber),
              ["отк","пок","ско","что","ест"].contains(where:{ key.starts(with:$0) }) else { return .unknown }
        let tolerance = min(4,key.count / 4)
        var best = tolerance+1, second = Int.max
        var intent = Intent.unknown
        for (kind, alternatives) in examples {
            for option in alternatives where abs(key.count - option.count) <= tolerance {
                let score = distance(key,option)
                if score < best {
                    if intent != kind { second = best }
                    best = score
                    intent = kind
                } else if kind != intent { second = min(score,second) }
            }
        }
        guard best <= tolerance, best < second else { return .unknown }
        return intent
    }
}
