"""Check repository-relative Markdown links and images in the packaged README."""

from pathlib import Path
from urllib.parse import unquote, urlsplit

import mistune


def destinations(nodes):
    for node in nodes:
        if node["type"] in {"link", "image"}:
            yield node["attrs"]["url"]
        yield from destinations(node.get("children", []))


root = Path.cwd().resolve()
text = (root / "README.md").read_text(encoding="utf-8")
if not text.strip() or "\x00" in text:
    raise SystemExit("README.md must contain nonempty UTF-8 prose")

parse = mistune.create_markdown(renderer="ast", plugins=["table", "strikethrough"])
errors = []
for destination in destinations(parse(text)):
    link = urlsplit(destination)
    if link.scheme or link.netloc or not link.path:
        continue
    target = (root / unquote(link.path)).resolve()
    if not target.is_relative_to(root) or ".git" in target.parts or not target.exists():
        errors.append(f"README.md has an invalid repository link: {destination!r}")
if errors:
    raise SystemExit("\n".join(errors))
