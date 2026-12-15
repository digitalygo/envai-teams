import os
import sys
from reportlab.lib.pagesizes import A4, landscape
from reportlab.pdfbase import pdfmetrics
from reportlab.pdfbase.ttfonts import TTFont
from reportlab.pdfgen import canvas as pdf_canvas

FONT_PATH = "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf"
FONT_NAME = "DejaVuSansMono"
FONT_SIZE = 8
LEADING = 10
MARGIN = 36
LINES_PER_PAGE = 50
MAX_INPUT_BYTES = 16777216
MAX_LINES = 10000
MAX_OUTPUT_BYTES = 16777216
MAX_PAGES = 200
MAX_LINE_BYTES = 8192
MAX_PHYSICAL_CHARS = 120


def render(input_path: str, output_path: str) -> int:
    if not os.path.isabs(input_path) or not os.path.isabs(output_path):
        return 1
    if not os.path.isfile(input_path) or not os.path.isfile(FONT_PATH):
        return 1
    input_size = os.path.getsize(input_path)
    if input_size < 1 or input_size > MAX_INPUT_BYTES:
        return 1
    with open(input_path, "rb") as handle:
        raw = handle.read(MAX_INPUT_BYTES + 1)
    if len(raw) != input_size or len(raw) > MAX_INPUT_BYTES:
        return 1
    try:
        text = raw.decode("utf-8")
    except UnicodeDecodeError:
        return 1
    if "\x00" in text or "\r" in text or not text.endswith("\n"):
        return 1
    parts = text.split("\n")
    if parts[-1] != "":
        return 1
    lines = parts[:-1]
    if len(lines) < 1 or len(lines) > MAX_LINES:
        return 1
    font = TTFont(FONT_NAME, FONT_PATH)
    pdfmetrics.registerFont(font)
    allowed = set(font.face.charToGlyph.keys())
    page_width, page_height = landscape(A4)
    available = page_width - 2 * MARGIN
    for line in lines:
        if line == "" or len(line) > MAX_PHYSICAL_CHARS:
            return 1
        encoded = line.encode("utf-8")
        if len(encoded) > MAX_LINE_BYTES:
            return 1
        for character in line:
            code = ord(character)
            if code < 32 or code == 127 or 128 <= code <= 159:
                return 1
            if code not in allowed:
                return 1
        if pdfmetrics.stringWidth(line, FONT_NAME, FONT_SIZE) > available:
            return 1
    page_count = (len(lines) + LINES_PER_PAGE - 1) // LINES_PER_PAGE
    if page_count < 1 or page_count > MAX_PAGES:
        return 1
    document = pdf_canvas.Canvas(output_path, pagesize=landscape(A4))
    for page_index in range(page_count):
        chunk = lines[page_index * LINES_PER_PAGE : (page_index + 1) * LINES_PER_PAGE]
        document.setFont(FONT_NAME, FONT_SIZE)
        for offset, line in enumerate(chunk):
            baseline = page_height - MARGIN - (offset + 1) * LEADING
            document.drawString(MARGIN, baseline, line)
        if page_index < page_count - 1:
            document.showPage()
    document.save()
    if not os.path.isfile(output_path):
        return 1
    output_size = os.path.getsize(output_path)
    if output_size < 1 or output_size > MAX_OUTPUT_BYTES:
        os.unlink(output_path)
        return 1
    with open(output_path, "rb") as handle:
        header = handle.read(5)
    if header != b"%PDF-":
        os.unlink(output_path)
        return 1
    return 0


def main(argv: list) -> int:
    if len(argv) != 3:
        return 1
    try:
        return render(argv[1], argv[2])
    except Exception:
        try:
            if len(argv) == 3 and os.path.isabs(argv[2]) and os.path.isfile(argv[2]):
                os.unlink(argv[2])
        except Exception:
            pass
        return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv))
