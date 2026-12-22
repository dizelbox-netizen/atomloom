"""Exact local aliases for reviewed formula identities, without execution."""
from collections.abc import Sequence
from dataclasses import dataclass
import json
import re
from types import MappingProxyType
from typing import Literal

from .reviewed_catalog import ReviewedFormula

_MAX_BYTES = 64 << 10
_MAX_ALIASES = 128
_MAX_LABEL_BYTES = 256
_ID = re.compile(r"[A-Za-z][A-Za-z0-9_.-]{0,63}")


def _error():
    return ValueError("invalid_intent_catalog")


def _normalize(text: str) -> str:
    if not isinstance(text, str):
        raise _error()
    try:
        if len(text.encode("utf-8")) > _MAX_LABEL_BYTES:
            raise _error()
    except UnicodeError:
        raise _error() from None
    if any(not c.isprintable() for c in text):
        raise _error()
    return text.strip().lower().removesuffix(".")


def _pairs(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise _error()
        result[key] = value
    return result


@dataclass(frozen=True)
class IntentAliasResolution:
    status: Literal["review_candidate", "clarify", "no_match"]
    choices: tuple[str, ...] = ()
    workflow_id: str | None = None


class IntentAliases:
    """Frozen routing metadata only. Selection is not approval or a plan pin."""

    def __init__(self, source: bytes, reviewed: Sequence[ReviewedFormula]):
        if not isinstance(source, bytes) or len(source) > _MAX_BYTES:
            raise _error()
        if len(reviewed) > 16:
            raise _error()
        known = set()
        for formula in reviewed:
            if (not isinstance(formula, ReviewedFormula) or not isinstance(formula.id, str)
                    or not _ID.fullmatch(formula.id) or formula.id in known):
                raise _error()
            known.add(formula.id)
        try:
            doc = json.loads(source.decode("utf-8"), object_pairs_hook=_pairs)
        except (UnicodeError, ValueError, RecursionError):
            raise _error() from None
        if (not isinstance(doc, dict) or set(doc) != {"schema", "aliases"}
                or type(doc["schema"]) is not int or doc["schema"] != 1):
            raise _error()
        rows = doc["aliases"]
        if not isinstance(rows, list) or len(rows) > _MAX_ALIASES:
            raise _error()
        index = {}
        for row in rows:
            if not isinstance(row, dict) or set(row) != {"text", "workflow_ids"}:
                raise _error()
            text = _normalize(row["text"])
            ids = row["workflow_ids"]
            if (not text or text in index or not isinstance(ids, list) or not 1 <= len(ids) <= 4
                    or any(not isinstance(workflow, str) or workflow not in known for workflow in ids)
                    or len(set(ids)) != len(ids)):
                raise _error()
            index[text] = tuple(sorted(ids))
        self._index = MappingProxyType(index)

    def resolve(self, request: str, choice: str | None = None) -> IntentAliasResolution:
        """Return only reviewed IDs. Unknown or malformed requests never fall back."""
        try:
            choices = self._index.get(_normalize(request), ())
        except ValueError:
            choices = ()
        if not choices:
            return IntentAliasResolution("no_match")
        if choice is not None:
            if not isinstance(choice, str) or choice not in choices:
                return IntentAliasResolution("clarify", choices)
            return IntentAliasResolution("review_candidate", choices, choice)
        if len(choices) == 1:
            return IntentAliasResolution("review_candidate", choices, choices[0])
        return IntentAliasResolution("clarify", choices)
