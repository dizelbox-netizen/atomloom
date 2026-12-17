# Определяем экземпляр ассистента перед отправкой сигнала. Номер из
# server.pid мог остаться от другого запуска и уже принадлежать другой программе.
assistant_listener() {
  lsof -nP -tiTCP:8700 -sTCP:LISTEN 2>/dev/null || true
}

assistant_process() {
  local args
  [[ "$1" =~ ^[1-9][0-9]*$ ]] || return 1
  args="$(ps -ww -p "$1" -o args= 2>/dev/null)" || return 1
  [[ " $args " == *"uvicorn server.main:app "* && " $args " == *" --port 8700 "* ]]
}
