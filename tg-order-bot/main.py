"""
Демо-бот приёма заявок для малого бизнеса.
Стек: Python 3.10+, aiogram 3.x, SQLite.

Запуск:
    export BOT_TOKEN="токен_от_BotFather"
    export OWNER_ID="ваш_telegram_id"
    .venv/bin/python main.py
"""
import asyncio
import logging
import os
import sys

from aiogram import Bot, Dispatcher, F, Router
from aiogram.client.default import DefaultBotProperties
from aiogram.client.session.aiohttp import AiohttpSession
from aiogram.enums import ParseMode
from aiogram.filters import Command, CommandStart
from aiogram.fsm.context import FSMContext
from aiogram.fsm.state import State, StatesGroup
from aiogram.fsm.storage.memory import MemoryStorage
from aiogram.types import KeyboardButton, Message, ReplyKeyboardMarkup, ReplyKeyboardRemove

import storage

BOT_TOKEN = os.environ.get("BOT_TOKEN", "")
OWNER_ID = int(os.environ["OWNER_ID"]) if os.environ.get("OWNER_ID", "").isdigit() else 0
PROXY = os.environ.get("TELEGRAM_PROXY", "")  # например: socks5://192.168.31.244:1080

router = Router()


class OrderForm(StatesGroup):
    name = State()
    contact = State()
    description = State()


def main_keyboard() -> ReplyKeyboardMarkup:
    return ReplyKeyboardMarkup(
        keyboard=[[KeyboardButton(text="📝 Оставить заявку")]],
        resize_keyboard=True,
    )


CANCEL_KEYBOARD = ReplyKeyboardMarkup(
    keyboard=[[KeyboardButton(text="❌ Отмена")]], resize_keyboard=True
)


@router.message(CommandStart())
async def cmd_start(message: Message, state: FSMContext) -> None:
    await state.clear()
    await message.answer(
        "Здравствуйте! 👋\n"
        "Я принимаю заявки для нашего бизнеса.\n"
        "Нажмите «📝 Оставить заявку» — и я задам пару коротких вопросов.",
        reply_markup=main_keyboard(),
    )


@router.message(Command("cancel"), F.text == "❌ Отмена")
async def cancel(message: Message, state: FSMContext) -> None:
    await state.clear()
    await message.answer("Заявка отменена. Если передумали — нажмите «📝 Оставить заявку».", reply_markup=main_keyboard())


@router.message(F.text == "📝 Оставить заявку")
async def start_form(message: Message, state: FSMContext) -> None:
    await state.set_state(OrderForm.name)
    await message.answer("Как вас зовут?", reply_markup=CANCEL_KEYBOARD)


@router.message(OrderForm.name)
async def process_name(message: Message, state: FSMContext) -> None:
    await state.update_data(name=message.text.strip())
    await state.set_state(OrderForm.contact)
    await message.answer("Оставьте контакт для связи: телефон или @username в Telegram.")


@router.message(OrderForm.contact)
async def process_contact(message: Message, state: FSMContext) -> None:
    await state.update_data(contact=message.text.strip())
    await state.set_state(OrderForm.description)
    await message.answer("Опишите вашу задачу или вопрос одним сообщением.")


@router.message(OrderForm.description)
async def process_description(message: Message, state: FSMContext) -> None:
    data = await state.get_data()
    order_id = storage.add_order(
        user_id=message.from_user.id,
        username=message.from_user.username,
        name=data["name"],
        contact=data["contact"],
        description=message.text.strip(),
    )
    await state.clear()
    await message.answer(
        f"Спасибо, {data['name']}! Заявка №{order_id} принята. ✅\n"
        "Мы свяжемся с вами в ближайшее время.",
        reply_markup=main_keyboard(),
    )
    if OWNER_ID:
        await message.bot.send_message(
            OWNER_ID,
            f"🔔 <b>Новая заявка №{order_id}</b>\n"
            f"Имя: {data['name']}\n"
            f"Контакт: {data['contact']}\n"
            f"Telegram: @{message.from_user.username or message.from_user.id}\n\n"
            f"{message.text}",
        )


@router.message(Command("admin"))
async def admin(message: Message) -> None:
    if not OWNER_ID or message.from_user.id != OWNER_ID:
        await message.answer("Команда доступна только владельцу.")
        return
    rows = storage.last_orders(10)
    lines = [f"Всего заявок: <b>{storage.count_orders()}</b>", ""]
    for row in rows:
        lines.append(
            f"№{row['id']} · {row['created_at']}\n"
            f"{row['name']} · {row['contact']} · @{row['username'] or '—'}\n"
            f"{row['description']}\n"
        )
    await message.answer("\n".join(lines) or "Заявок пока нет.", reply_markup=main_keyboard())


async def main() -> None:
    if not BOT_TOKEN:
        sys.exit("Ошибка: задайте переменную окружения BOT_TOKEN (токен от @BotFather).")
    if not OWNER_ID:
        sys.exit("Ошибка: задайте переменную окружения OWNER_ID (ваш Telegram ID, узнать: @userinfobot).")

    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(name)s: %(message)s")
    storage.init_db()
    session = AiohttpSession(proxy=PROXY) if PROXY else None
    bot = Bot(token=BOT_TOKEN, session=session, default=DefaultBotProperties(parse_mode=ParseMode.HTML))
    dp = Dispatcher(storage=MemoryStorage())
    dp.include_router(router)
    await bot.delete_webhook(drop_pending_updates=True)
    await dp.start_polling(bot)


if __name__ == "__main__":
    asyncio.run(main())
