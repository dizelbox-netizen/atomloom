"""Полноценный рендер .pptx в картинки слайдов (server/pptx_render.py,
уточнение владельца 22.12: текстовый разбор «упрощённый», нужен вид с
реальными стилями и фоном — LibreOffice → PDF → PNG с кэшем по хэшу)."""
from pathlib import Path

import pytest

from server import config
from server.pptx_render import (MAX_SLIDES, cache_png_path, deck_with_images,
                                render_pptx)

pptx = pytest.importorskip("pptx")
from pptx import Presentation  # noqa: E402


def _make_pptx(path: Path, slides: int = 1):
    prs = Presentation()
    for _ in range(slides):
        prs.slides.add_slide(prs.slide_layouts[6])
    prs.save(str(path))


def _fake_pngs(d: Path, n: int) -> list[Path]:
    d.mkdir(parents=True, exist_ok=True)
    out = []
    for i in range(n):
        p = d / ("slide-%d.png" % i)
        p.write_bytes(b"\x89PNG fake-%d" % i)
        out.append(p)
    (d / "meta.json").write_text('{"slides": %d}' % n, encoding="utf-8")
    return out


def test_cached_render_reused(tmp_path, monkeypatch):
    f = tmp_path / "demo.pptx"
    _make_pptx(f)
    d = tmp_path / "cache" / "abc"
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "cache")
    monkeypatch.setattr("server.pptx_render.cache_dir",
                        lambda p: ("abc", d))
    _fake_pngs(d, 2)
    # soffice не должен вызываться: конвертация уже в кэше
    monkeypatch.setattr("server.pptx_render._find_soffice",
                        lambda: None)
    pngs = render_pptx(f)
    assert pngs and len(pngs) == 2 and pngs[0].name == "slide-0.png"


def test_render_none_without_soffice(tmp_path, monkeypatch):
    f = tmp_path / "demo.pptx"
    _make_pptx(f)
    d = tmp_path / "cache" / "abc"
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "cache")
    monkeypatch.setattr("server.pptx_render.cache_dir",
                        lambda p: ("abc", d))
    monkeypatch.setattr("server.pptx_render._find_soffice", lambda: None)
    assert render_pptx(f) is None


def test_render_none_for_missing_file(tmp_path):
    assert render_pptx(tmp_path / "нет-файла.pptx") is None


def test_deck_with_images_extends_and_labels(tmp_path, monkeypatch):
    f = tmp_path / "demo.pptx"
    _make_pptx(f, slides=1)
    d = tmp_path / "cache" / "abc"
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "cache")
    monkeypatch.setattr("server.pptx_render.cache_dir",
                        lambda p: ("abc", d))
    _fake_pngs(d, 3)
    deck = dict(title="Демо", slides=[dict(title="Титул", bullets=["a"])])
    out = deck_with_images(deck, f)
    assert len(out["slides"]) == 3  # дополнен до числа картинок
    assert out["slides"][0]["image"] == "/api/deck-render/abc/slide-0.png"
    assert out["slides"][0]["title"] == "Титул"  # текст не потерян
    assert out["slides"][2]["image"] == "/api/deck-render/abc/slide-2.png"


def test_deck_without_images_unchanged(tmp_path, monkeypatch):
    f = tmp_path / "demo.pptx"
    _make_pptx(f)
    d = tmp_path / "cache" / "abc"
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "cache")
    monkeypatch.setattr("server.pptx_render.cache_dir",
                        lambda p: ("abc", d))
    monkeypatch.setattr("server.pptx_render.render_pptx", lambda p: None)
    deck = dict(title="Демо", slides=[dict(title="Титул")])
    assert deck_with_images(deck, f) == deck


def test_cache_png_path_validates_key_and_name(tmp_path, monkeypatch):
    d = tmp_path / "pptx-cache" / "0123456789abcdef"
    monkeypatch.setattr(config, "RUNTIME", tmp_path)
    _fake_pngs(d, 2)
    assert cache_png_path("0123456789abcdef", "slide-1.png") == d / "slide-1.png"
    assert cache_png_path("0123456789abcdef", "slide-9.png") is None
    assert cache_png_path("../etc", "slide-0.png") is None  # не hex
    assert cache_png_path("0123456789abcdef", "../../x.png") is None
    assert cache_png_path("0123456789abcdef", "slide-999.png") is None


def test_max_slides_upper_bound():
    assert MAX_SLIDES >= 40  # не меньше лимита текстового deck


# --- HTTP-роуты: deck отдаёт картинки, PNG отдаётся из кэша ---

from fastapi.testclient import TestClient  # noqa: E402

from server import main  # noqa: E402


@pytest.fixture()
def client(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "RESULTS", tmp_path / "results")
    monkeypatch.setattr(config, "ARTIFACTS", tmp_path / "artifacts")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "ROOT", tmp_path)
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES, config.RESULTS, config.ARTIFACTS):
        d.mkdir(parents=True)
    return TestClient(main.app)


def test_inbox_deck_route_with_images(client, tmp_path, monkeypatch):
    f = config.INBOX / "2026" / "12" / "22" / "demo.pptx"
    f.parent.mkdir(parents=True)
    _make_pptx(f)
    d = config.RUNTIME / "pptx-cache" / "abcdef0123456789"
    _fake_pngs(d, 2)
    monkeypatch.setattr("server.pptx_render.cache_dir",
                        lambda p: ("abcdef0123456789", d))
    monkeypatch.setattr("server.pptx_render.render_pptx",
                        lambda p: _fake_pngs(d, 2) if p == f else None)
    resp = client.get("/api/inbox/deck/2026/12/22/demo.pptx")
    assert resp.status_code == 200, resp.text
    deck = resp.json()
    assert deck["slides"][0]["image"] == \
        "/api/deck-render/abcdef0123456789/slide-0.png"


def test_inbox_deck_route_fallback_without_render(client, tmp_path, monkeypatch):
    f = config.INBOX / "demo.pptx"
    _make_pptx(f)
    monkeypatch.setattr("server.pptx_render.render_pptx", lambda p: None)
    resp = client.get("/api/inbox/deck/demo.pptx")
    assert resp.status_code == 200
    assert "image" not in resp.json()["slides"][0]


def test_deck_render_png_served(client, tmp_path):
    d = config.RUNTIME / "pptx-cache" / "abcdef0123456789"
    _fake_pngs(d, 1)
    resp = client.get("/api/deck-render/abcdef0123456789/slide-0.png")
    assert resp.status_code == 200
    assert resp.headers["content-type"].startswith("image/png")
    assert client.get("/api/deck-render/zzz/slide-0.png").status_code == 404
    assert client.get("/api/deck-render/abcdef0123456789/evil.png").status_code == 404
