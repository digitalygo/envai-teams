export type MarkdownSelection = {
  start: number;
  end: number;
};

export type MarkdownText = {
  value: string;
  selection: MarkdownSelection;
};

export const markdownFence = '```';

const orderedMarker = /^\d+\. /;

function lineBounds(value: string, position: number): MarkdownSelection {
  const clamped = Math.max(0, Math.min(position, value.length));
  const start = clamped === 0 ? 0 : value.lastIndexOf('\n', clamped - 1) + 1;
  const newline = value.indexOf('\n', clamped);
  return { start, end: newline === -1 ? value.length : newline };
}

function blockBounds(value: string, selection: MarkdownSelection): MarkdownSelection {
  const lastSelected = selection.end > selection.start ? selection.end - 1 : selection.end;
  return {
    start: lineBounds(value, selection.start).start,
    end: lineBounds(value, lastSelected).end,
  };
}

export function wrapSelection(
  value: string,
  selection: MarkdownSelection,
  prefix: string,
  suffix: string,
): MarkdownText {
  const { start, end } = selection;
  const selected = value.slice(start, end);
  const isWrapped =
    selected.length >= prefix.length + suffix.length &&
    selected.startsWith(prefix) &&
    selected.endsWith(suffix);
  if (isWrapped) {
    const inner = selected.slice(prefix.length, selected.length - suffix.length);
    return {
      value: value.slice(0, start) + inner + value.slice(end),
      selection: { start, end: start + inner.length },
    };
  }
  const innerStart = start + prefix.length;
  return {
    value: value.slice(0, start) + prefix + selected + suffix + value.slice(end),
    selection: { start: innerStart, end: innerStart + selected.length },
  };
}

export function prefixLines(
  value: string,
  selection: MarkdownSelection,
  prefix: string,
): MarkdownText {
  if (selection.start === selection.end) {
    const line = lineBounds(value, selection.start);
    const offsetInLine = selection.start - line.start;
    if (value.slice(line.start, line.start + prefix.length) === prefix) {
      const caret = offsetInLine < prefix.length ? line.start : selection.start - prefix.length;
      return {
        value: value.slice(0, line.start) + value.slice(line.start + prefix.length),
        selection: { start: caret, end: caret },
      };
    }
    const caret = selection.start + prefix.length;
    return {
      value: value.slice(0, line.start) + prefix + value.slice(line.start),
      selection: { start: caret, end: caret },
    };
  }
  const { start: from, end: to } = blockBounds(value, selection);
  const lines = value.slice(from, to).split('\n');
  const meaningful = lines.filter((line) => line.trim() !== '');
  if (meaningful.length === 0) {
    return { value, selection };
  }
  const removing = meaningful.every((line) => line.startsWith(prefix));
  const next = lines
    .map((line) => {
      if (line.trim() === '') {
        return line;
      }
      return removing ? line.slice(prefix.length) : prefix + line;
    })
    .join('\n');
  return {
    value: value.slice(0, from) + next + value.slice(to),
    selection: { start: from, end: from + next.length },
  };
}

export function numberedLines(value: string, selection: MarkdownSelection): MarkdownText {
  if (selection.start === selection.end) {
    const line = lineBounds(value, selection.start);
    const current = value.slice(line.start, line.end);
    const withoutMarker = current.replace(orderedMarker, '');
    const markerLength = current.length - withoutMarker.length;
    const offsetInLine = selection.start - line.start;
    if (markerLength > 0) {
      const caret = offsetInLine < markerLength ? line.start : selection.start - markerLength;
      return {
        value: value.slice(0, line.start) + withoutMarker + value.slice(line.end),
        selection: { start: caret, end: caret },
      };
    }
    const caret = selection.start + '1. '.length;
    return {
      value: value.slice(0, line.start) + '1. ' + value.slice(line.start),
      selection: { start: caret, end: caret },
    };
  }
  const { start: from, end: to } = blockBounds(value, selection);
  const lines = value.slice(from, to).split('\n');
  const meaningful = lines.filter((line) => line.trim() !== '');
  if (meaningful.length === 0) {
    return { value, selection };
  }
  const removing = meaningful.every((line) => orderedMarker.test(line));
  let counter = 0;
  const next = lines
    .map((line) => {
      if (line.trim() === '') {
        return line;
      }
      if (removing) {
        return line.replace(orderedMarker, '');
      }
      counter += 1;
      return `${counter}. ` + line.replace(orderedMarker, '');
    })
    .join('\n');
  return {
    value: value.slice(0, from) + next + value.slice(to),
    selection: { start: from, end: from + next.length },
  };
}

export function fenceSelection(value: string, selection: MarkdownSelection): MarkdownText {
  const { start: from, end: to } = blockBounds(value, selection);
  const segment = value.slice(from, to);
  const contentStart = from + markdownFence.length + 1;
  return {
    value: `${value.slice(0, from)}${markdownFence}\n${segment}\n${markdownFence}${value.slice(to)}`,
    selection:
      segment === ''
        ? { start: contentStart, end: contentStart }
        : { start: contentStart, end: contentStart + segment.length },
  };
}

export function linkSelection(
  value: string,
  selection: MarkdownSelection,
  placeholder: string,
): MarkdownText {
  const { start, end } = selection;
  const selected = value.slice(start, end);
  if (selected === '') {
    const label = `[${placeholder}](https://)`;
    return {
      value: value.slice(0, start) + label + value.slice(end),
      selection: { start: start + 1, end: start + 1 + placeholder.length },
    };
  }
  const urlStart = start + selected.length + 3;
  return {
    value: value.slice(0, start) + `[${selected}](https://)` + value.slice(end),
    selection: { start: urlStart, end: urlStart + 'https://'.length },
  };
}
