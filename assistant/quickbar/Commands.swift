import Foundation

struct QuickError: LocalizedError {
    let errorDescription: String?
    init(_ text: String) { errorDescription = text }
}

enum Intent: Equatable {
    case inbox, mail, tasks, results, duty, agents, queue, home, search(String)
    case guide(String), press(String), draft(String), unknown

    static func parse(_ raw: String) -> Self {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        let s = trimmed.lowercased().replacingOccurrences(of: "ё", with: "е")
            .trimmingCharacters(in: .punctuationCharacters.union(.whitespacesAndNewlines))
        for p in ["найди ", "найти ", "поиск ", "ищи ", "поищи "] where s.hasPrefix(p) {
            let q = String(trimmed.dropFirst(p.count)).trimmingCharacters(in: CharacterSet(charactersIn: " .?!"))
            return q.isEmpty ? .unknown : .search(q)
        }
        for p in ["где кнопка ", "подсвети ", "покажи где ", "где "] where s.hasPrefix(p) {
            return .guide(String(s.dropFirst(p.count)))
        }
        for p in ["нажми кнопку ", "нажми "] where s.hasPrefix(p) {
            return .press(String(s.dropFirst(p.count)))
        }
        for p in ["создай задачу ", "поставь задачу ", "новая задача ", "задача "] where s.hasPrefix(p) {
            return .draft(String(trimmed.dropFirst(p.count)))
        }
        if s.range(of: #"^(сколько|покажи|есть ли) (у меня )?(нов\p{L}* )?(писем|письма|писем в почте)$"#,
                   options: .regularExpression) != nil { return .mail }
        if s == "сколько задач в работе" || s == "что в работе" { return .tasks }
        let object = s.replacingOccurrences(of: #"^(открой(те)?|открывай|покажи(те)?|открыть|показать|перейди в) (мне )?(раздел )?"#,
                                           with: "", options: .regularExpression)
        switch object {
        case "входящие", "входящих", "почта", "почту": return .inbox
        case "главную", "главная", "главную страницу", "главная страница", "сводку", "сводка": return .home
        case "очередь", "состояние очереди", "состояние в очереди", "диагностику", "диагностика": return .queue
        case "агенты", "агентов", "автоматизацию": return .agents
        case "результаты", "результаты работы", "результаты агентов", "последние результаты": return .results
        case "дежурство", "дежурства": return .duty
        case "поиск": return .search("")
        case "задачи", "текущие задачи", "активные задачи", "задачи в работе": return .tasks
        default: return .unknown
        }
    }
}

struct Link: Identifiable {
    var id: URL { url }
    let title: String
    let url: URL
    init(_ title: String, page: String, q: String? = nil) {
        self.title = title
        url = Local.url("/", ["page": page, "q": q].compactMapValues { $0 })
    }
    init(_ title: String, taskID: String) {
        self.title = title
        url = Local.url("/", ["task": taskID])
    }
}

struct Answer {
    let title: String
    var detail: String = ""
    var links: [Link] = []
}

typealias Row = [String:Any]
final class NoRedirects: NSObject, URLSessionTaskDelegate {
    func urlSession(_ session: URLSession, task: URLSessionTask,
                    willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void) {
        completionHandler(nil)
    }
}

enum Local {
    private static let session: URLSession = {
        let config = URLSessionConfiguration.ephemeral
        config.httpShouldSetCookies = false
        config.urlCache = nil
        config.connectionProxyDictionary = [:]
        config.timeoutIntervalForResource = 6
        return URLSession(configuration: config, delegate: NoRedirects(), delegateQueue: nil)
    }()

    static func url(_ path: String, _ query: [String:String] = [:]) -> URL {
        var u = URLComponents(string: "http://127.0.0.1:8700")!
        u.path = path
        if !query.isEmpty {
            u.queryItems = query.map { URLQueryItem(name: $0.key, value: $0.value) }
            u.percentEncodedQuery = u.percentEncodedQuery?.replacingOccurrences(of: "+", with: "%2B")
        }
        return u.url!
    }

    static func fetch(_ path: String, query: [String:String] = [:], post: Row? = nil) async throws -> Data {
        var req = URLRequest(url: url("/api/" + path, query))
        if let post {
            req.httpMethod = "POST"
            req.httpBody = try JSONSerialization.data(withJSONObject: post)
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        let (data, response) = try await session.data(for: req)
        guard let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode)
        else { throw QuickError("Ассистент не выполнил запрос") }
        return data
    }

    static func get<T>(_ path: String, _ query: [String:String] = [:]) async throws -> T {
        let data = try await fetch(path, query: query)
        guard let value = try JSONSerialization.jsonObject(with: data) as? T
        else { throw QuickError("Не удалось прочитать ответ ассистента") }
        return value
    }

    static func taskPayload(_ text: String, excerpt: ChatExcerpt?) -> Row {
        guard let excerpt else { return ["text":text, "source":"web"] }
        var payload: Row = ["text":excerpt.taskText(text),"source":"quickbar"]
        if let link = excerpt.permalink { payload["context_links"] = [link] }
        return payload
    }

    static func create(_ text: String, excerpt: ChatExcerpt? = nil) async throws -> Answer {
        let data = try await fetch("tasks", post: taskPayload(text,excerpt:excerpt))
        guard let row = try JSONSerialization.jsonObject(with: data) as? Row,
              let id = row["duplicate_of"] as? String ?? row["id"] as? String else {
            throw QuickError("Проверьте список задач перед повтором")
        }
        return Answer(title: row["duplicate_of"] is String ? "Такая задача уже есть" : "Задача создана",
                      links: [Link(id, taskID: id)])
    }

    static func lookup(_ intent: Intent) async throws -> Answer {
        switch intent {
        case .inbox:
            let row: Row = try await get("inbox/items", ["filter":"new","scope":"all"])
            guard let new = row["count"] as? Int, let items = row["items"] as? [Row] else {
                throw QuickError("Не удалось получить входящие")
            }
            let titles = items.prefix(3).compactMap { item -> String? in
                guard let title = item["title"] as? String else { return nil }
                return "• " + title.replacingOccurrences(of:"\n",with:" ").prefix(65)
            }
            return Answer(title:"Новых входящих · \(new)",detail:titles.joined(separator:"\n"),
                          links:[Link("Открыть входящие",page:"inbox")])
        case .mail:
            let row: Row = try await get("inbox/items",["filter":"new","scope":"all"])
            guard let items = row["items"] as? [Row] else { throw QuickError("Не удалось прочитать почту") }
            let n = items.filter { $0["source"] as? String == "email" }.count
            return Answer(title:"Новых писем · \(n)",links:[Link("Входящие",page:"inbox")])
        case .queue, .home, .agents:
            let h: Row = try await get("health")
            guard let open = h["open_tasks"] as? Int, let run = h["in_progress"] as? Int else {
                throw QuickError("Нет данных об очереди")
            }
            if intent == .agents {
                let agents = (h["orchestrator"] as? Row)?["agents"] as? [String:Row] ?? [:]
                let names = agents.keys.sorted().filter { agents[$0]?["enabled"] as? Bool == true }
                return Answer(title:"Включено агентов · \(names.count)", detail:names.joined(separator:"  ·  "),
                              links:[Link("Управление агентами",page:"agents")])
            }
            let stuck = (h["stuck_tasks"] as? Row)?["total"] as? Int
            return Answer(title:"В работе · \(run)     В очереди · \(open)",
                          detail:stuck.map { "Зависло задач · \($0)" } ?? "",
                          links:[intent == .home ? Link("Главная",page:"home") : Link("Диагностика",page:"diagnostics")])
        case .tasks, .results:
            let running = intent == .tasks
            let rows: [Row] = try await get("tasks/search",["q":"","status":running ? "in_progress" : "done","limit":"3"])
            let links = rows.compactMap { row -> Link? in
                guard let id = row["id"] as? String else { return nil }
                let title = row["title"] as? String ?? id
                return Link(title.isEmpty ? id : title, taskID:id)
            }
            return Answer(title:running ? (links.isEmpty ? "Сейчас нет задач в работе" : "Задачи в работе") : "Последние результаты",
                          links:links + [Link(running ? "Все задачи" : "Все результаты", page:running ? "tasks" : "home")])
        case .duty:
            let row: Row = try await get("overview/day")
            let n = row["waiting_count"] as? Int
            return Answer(title:"Дежурство",detail:n.map { "Во входящих и дежурстве ждут ответа · \($0)" } ?? "",
                          links:[Link("Открыть дежурство",page:"duty")])
        case .search(let q):
            if q.isEmpty { return Answer(title:"Поиск",detail:"Напишите «Найди» и тему или номер задачи.",
                                          links:[Link("Открыть поиск",page:"search")]) }
            let data: Row = try await get("context/search",["q":q,"browse":"true","limit":"3"])
            guard let rows = data["items"] as? [Row] else { throw QuickError("Поиск недоступен") }
            let hits = rows.compactMap { r -> Link? in
                guard let id = r["task_id"] as? String else { return nil }
                return Link(r["title"] as? String ?? id,taskID:id)
            }
            return Answer(title:rows.isEmpty ? "Ничего не найдено" : "Поиск по запросу «\(q)»",
                          detail:hits.isEmpty ? (rows.first?["title"] as? String ?? "") : "",
                          links:hits + [Link("Полный поиск",page:"search",q:q)])
        default: throw QuickError("Команду нужно уточнить")
        }
    }
}
