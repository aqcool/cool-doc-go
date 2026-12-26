"""Optional differential test for binary Office, flat/packed OpenDocument and RTF."""
import json
import re
import subprocess
import tempfile
import xml.etree.ElementTree as ET
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
HERE = Path(__file__).resolve().parent


def attr(element, key, default=""):
    return next((v for k, v in element.attrib.items() if k.endswith("}" + key)), default)


def text(element):
    return " ".join("".join(element.itertext()).split())


def sheet(table, display=False):
    values, merges = {}, {}
    row = 0
    for tr in table.findall(".//{*}table-row"):
        height = int(attr(tr, "number-rows-repeated", 1))
        col = 0
        for cell in tr:
            if not cell.tag.endswith(("}table-cell", "}covered-table-cell")):
                continue
            width = int(attr(cell, "number-columns-repeated", 1))
            span = tuple(int(attr(cell, "number-" + axis + "-spanned", 1))
                         for axis in ("rows", "columns"))
            value = "\n".join("".join(p.itertext()) if display else text(p)
                              for p in cell.findall(".//{*}p"))
            if not display:
                value = attr(cell, "date-value") or value
            # Calc can expose boolean formula results as numeric 0/1.
            formula = attr(cell, "formula")
            if not display and formula in ("of:=FALSE()", "of:=TRUE()") and value in ("0", "1"):
                value = "TRUE" if value == "1" else "FALSE"
            value = value.strip()
            if value:
                if span != (1, 1):
                    merges[row, col] = span
                for r in range(row, row + height):
                    for c in range(col, col + width):
                        values[r, c] = value
            col += width
        row += height
    return values, merges


def native(blocks):
    values, merges = {}, {}
    for block in blocks:
        if block["type"] not in ("table", "chart"):
            continue
        region = block.get("regions", [{}])[0].get("range", "A1")
        letters, digits = re.match(r"([A-Z]+)(\d+)", region).groups()
        top, left = int(digits) - 1, 0
        for ch in letters:
            left = left * 26 + ord(ch) - 64
        left -= 1
        table = block["table"]
        for r, row in enumerate(table["rows"], top):
            for c, value in enumerate(row, left):
                if value.strip():
                    values[r, c] = value.strip()
        for r, c, h, w in table.get("merges", []):
            merges[top + r, left + c] = h, w
    return values, merges


def check(path, doc, body, display=False):
    def compare(label, actual, expected):
        if actual != expected:
            raise AssertionError(f"{path.name} {label}\nGo {actual}\nLibreOffice {expected}")

    for e in body.iter():
        if e.tag.endswith(("}line-break", "}s", "}tab")):
            e.text = " "
    if path.suffix in (".xls", ".fods"):
        sheets = body.findall("./{*}spreadsheet/{*}table")
        compare("sheet names", [p["name"] for p in doc["pages"]], [attr(t, "name") for t in sheets])
    elif path.suffix in (".ppt", ".fodp"):
        sheets = body.findall("./{*}presentation/{*}page")
        compare("slides", len(doc["pages"]), len(sheets))
    else:
        sheets = [body]
    cells = spans = 0
    for i, page in enumerate(sheets, 1):
        blocks = [b for b in doc["blocks"] if b.get("regions", [{}])[0].get("page", 1) == i]
        images = [f for f in page.findall(".//{*}frame")
                  if f.find("{*}image") is not None and f.find("{*}table") is None]
        compare("image count", sum(bool(b.get("uri")) for b in blocks if b["type"] == "image"), len(images))
        if path.suffix in (".xls", ".fods"):
            pairs = [(sheet(page, display), blocks)]
        else:
            notes = page.find("{*}notes")
            if notes is not None:
                expected = [text(p) for f in notes.findall("{*}frame") if attr(f, "class") == "notes"
                            for p in f.findall(".//{*}p") if text(p)]
                # Notes from a drawing have a slide box. Speaker notes have only a page.
                actual = [b["text"] for b in blocks if b["type"] == "note" and "box" not in b["regions"][0]]
                compare("speaker notes", actual, expected)
                page.remove(notes)
            tables = page.findall(".//{*}table")
            actual = [[b] for b in blocks if b["type"] in ("table","chart")]
            compare("chart count", sum(b["type"] == "chart" for b in blocks),
                    len(page.findall(".//{*}chart/{*}table")))
            compare("tables", len(actual), len(tables))
            pairs = [(sheet(t), group) for t, group in zip(tables, actual)]
            for f in images:
                f.clear()
            for t in tables:
                for tr in t.findall(".//{*}table-row"):
                    tr.clear()
            expected = [text(e) for e in page.iter() if e.tag.endswith(("}h", "}p")) and text(e)]
            actual = [" ".join(b["text"].split()) for b in blocks if b["type"] in ("heading", "text", "list")]
            compare("reading order", actual, expected)
            if path.suffix in (".doc", ".fodt"):
                compare("outline", [b["level"] for b in blocks if b["type"] == "heading"],
                        [int(attr(h, "outline-level")) for h in page.findall(".//{*}h")])
        for (values, merges), group in pairs:
            got, spans_found = native(group)
            compare(f"page {i} cells", got, values)
            compare(f"page {i} merges", spans_found, merges)
            cells += len(values)
            spans += len(merges)
    print(f"{path.name} OK  cells={cells}  merges={spans}")


def main():
    with tempfile.TemporaryDirectory() as folder:
        out = Path(folder)
        cli = out / "cooldoc"
        subprocess.run(["go", "build", "-o", cli, "./cmd/cooldoc"], cwd=ROOT, check=True)
        def parse(path):
            return json.loads(subprocess.check_output([cli, "parse", path], timeout=30))

        office = ["soffice", "-env:UserInstallation=" + (out / "profile").as_uri(), "--headless"]
        subprocess.run(office + ["--version"], check=True)
        for ext, fmt in [("doc", "fodt"), ("xls", "fods"), ("ppt", "fodp")]:
            files = [ROOT / "examples" / ext / ("sample." + ext)]
            files += {"doc": [ROOT / "examples/doc/simple-table.doc", HERE / "detail.doc"],
                      "xls": [ROOT / "examples/xls/DateFormats.xls", ROOT / "examples/xls/merged.xls",
                              HERE / "biff5.xls", HERE / "formats.xls"],
                      "ppt": [HERE / "table.ppt"]}[ext]
            name = {"doc": "real-charts", "xls": "real-ole", "ppt": "real-3dpie"}[ext]
            source = ROOT / "examples" / (ext + "x") / (name + "." + ext + "x")
            subprocess.run(office + ["--convert-to", ext, "--outdir", out, source], check=True, timeout=90)
            files.append(out / (name + "." + ext))
            formats = [fmt, fmt[1:]]
            if ext == "doc":
                formats.append("rtf")
            for target in formats:
                subprocess.run(office + ["--convert-to", target, "--outdir", out, *files],
                               check=True, timeout=90)
            for path in files:
                flat = out / (path.stem + "." + fmt)
                check(path, parse(path), ET.parse(flat).find("{*}body"))
                odf = parse(flat)
                check(flat, odf, ET.parse(flat).find("{*}body"), display=True)
                if parse(flat.with_suffix("." + fmt[1:])) != odf:
                    raise AssertionError(f"{flat.name}: packed and flat ODF differ")
                if ext == "doc":
                    # RTF export can flatten heading styles and replace charts with pictures.
                    def content(doc):
                        return [(b.get("text"), b.get("table"), bool(b.get("uri")))
                                for b in doc["blocks"] if b["type"] != "chart"]
                    rtf = flat.with_suffix(".rtf")
                    if content(parse(rtf)) != content(odf):
                        raise AssertionError(f"{rtf.name}: text, table or picture count differs")
                    print(f"{rtf.name} OK")


if __name__ == "__main__":
    main()
