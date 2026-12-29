"""時刻ユーティリティ（Asia/Tokyo 固定・オフセット付き ISO 文字列）."""

from __future__ import annotations

from datetime import datetime, timedelta, timezone

from .config import TZ_NAME

try:  # Python 3.9+
    from zoneinfo import ZoneInfo

    TZ = ZoneInfo(TZ_NAME)
except Exception:  # pragma: no cover - zoneinfo が無い環境向けフォールバック
    TZ = timezone(timedelta(hours=9), TZ_NAME)

ISO_FORMAT = "%Y-%m-%dT%H:%M:%S%z"


def _iso_text(dt: datetime) -> str:
    """'+0900' ではなく '+09:00' を返す。"""
    text = dt.strftime(ISO_FORMAT)
    if len(text) >= 5 and text[-5] in "+-" and text[-4:].isdigit():
        return text[:-2] + ":" + text[-2:]
    return text


def now() -> datetime:
    return datetime.now(TZ)


def now_ms() -> int:
    return int(now().timestamp() * 1000)


def to_ms(dt: datetime) -> int:
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=TZ)
    return int(dt.timestamp() * 1000)


def from_ms(ms: int) -> datetime:
    return datetime.fromtimestamp(ms / 1000.0, TZ)


def iso(ms: int) -> str:
    """epoch ms -> '2026-11-24T19:20:00+09:00'"""
    return _iso_text(from_ms(int(ms)))


def iso_for_datetime(dt: datetime) -> str:
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=TZ)
    return _iso_text(dt.astimezone(TZ))


def parse_ts(value: object) -> int | None:
    """ISO 文字列（オフセット無しは Asia/Tokyo とみなす）-> epoch ms。失敗は None。"""
    if value is None:
        return None
    if isinstance(value, (int, float)):
        number = float(value)
        if number != number or number in (float("inf"), float("-inf")):
            return None
        # 秒かミリ秒かを桁で判定
        return int(number * 1000) if number < 1e11 else int(number)
    text = str(value).strip()
    if not text:
        return None
    if text.endswith("Z"):
        text = text[:-1] + "+00:00"
    try:
        dt = datetime.fromisoformat(text.replace(" ", "T", 1))
    except ValueError:
        return None
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=TZ)
    return int(dt.timestamp() * 1000)


def minute_of_day(ms: int) -> int:
    dt = from_ms(ms)
    return dt.hour * 60 + dt.minute


def date_text(ms: int) -> str:
    return from_ms(int(ms)).strftime("%Y-%m-%d")


def datetime_text(ms: int) -> str:
    """'2026-11-24 19:20'（モックアップの updated 形式）"""
    return from_ms(int(ms)).strftime("%Y-%m-%d %H:%M")


def short_ts(ms: int | None) -> str:
    """'11/24 19:20'"""
    if not ms:
        return "—"
    return from_ms(int(ms)).strftime("%m/%d %H:%M")


def time_only(ms: int | None) -> str:
    if not ms:
        return "—"
    return from_ms(int(ms)).strftime("%H:%M:%S")
