#!/usr/bin/env python3
"""Merge the old Web application's SQLite chat history into a Wails profile."""

import argparse
from datetime import datetime, timezone
from hashlib import sha256
import json
import os
from pathlib import Path
import sqlite3
import tempfile


def read_legacy(path):
    by_id = {}
    with sqlite3.connect(f"{path.resolve().as_uri()}?mode=ro", uri=True) as connection:
        rows = connection.execute(
            """SELECT session_id, content, importance, timestamp
               FROM episodic_memories WHERE memory_type = 'episodic'
               ORDER BY timestamp, rowid"""
        )
        for session, content, importance, timestamp in rows:
            if session not in by_id:
                by_id[session] = {
                    "id": "legacy-" + sha256(session.encode()).hexdigest()[:32],
                    "title": "导入的对话", "messages": [],
                }
            item = by_id[session]
            if content.startswith("AI: "):
                role, content = "assistant", content[4:]
            elif content.startswith("Human: "):
                role, content = "user", content[7:]
            else:
                role = "assistant" if importance >= 0.55 else "user"
            if role == "user" and not any(msg["role"] == "user" for msg in item["messages"]):
                title = " ".join(content.split())
                item["title"] = title[:24] + ("…" if len(title) > 24 else "")
            item["messages"].append({"role": role, "content": content})
            stamp = datetime.fromisoformat(timestamp)
            item["updatedAt"] = stamp.astimezone(timezone.utc).isoformat()
    return by_id.values()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("sqlite_file", type=Path)
    parser.add_argument("conversations_json", type=Path)
    args = parser.parse_args()
    destination = args.conversations_json.expanduser()
    existing = json.loads(destination.read_text(encoding="utf-8")) if destination.exists() else []
    existing_ids = {item["id"] for item in existing}
    new = [item for item in read_legacy(args.sqlite_file) if item["id"] not in existing_ids]
    if new:
        destination.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        with tempfile.NamedTemporaryFile(mode="w", encoding="utf-8", dir=destination.parent, delete=False) as file:
            try:
                json.dump(existing + new, file, ensure_ascii=False)
                file.flush()
                os.fsync(file.fileno())
                file.close()
                os.replace(file.name, destination)
            finally:
                Path(file.name).unlink(missing_ok=True)
    print(f"导入 {len(new)} 个对话，保留 {len(existing)} 个已有对话。")


if __name__ == "__main__":
    main()
