from server import config, llm
from server.tools.registry import register


@register("ask", "Консультация у модели-советника (вторая модель, без инструментов)",
          {"prompt": {"type": "string"}}, ["prompt"])
def handler(args: dict, ctx: dict):
    prompt = args["prompt"]
    # несколько советников (список ролей adviser): пробуем по кругу, упавший
    # провайдер пропускаем — отвечает первый живой
    try:
        resp = llm.chat_with_fallback(
            "", [{"role": "user", "content": prompt}], role="adviser",
            # assistant-008: запрос к советнику — роутеру (shadow)
            task=dict(text=prompt),
            temperature=config.LLM_TEMPERATURE_ADVISER)
        return {"answer": resp.text}
    except Exception as e:
        return {"error": str(e)}
