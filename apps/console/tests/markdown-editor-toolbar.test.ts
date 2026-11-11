import { describe, expect, it } from 'vitest';
import { safePromptLink } from '@/lib/markdown/safe-link';
import {
  fenceSelection,
  linkSelection,
  numberedLines,
  prefixLines,
  wrapSelection,
  type MarkdownSelection,
} from '@/lib/markdown/toolbar';

function at(start: number, end = start): MarkdownSelection {
  return { start, end };
}

describe('wrapSelection', () => {
  it('wraps the selected text and keeps the selection on it', () => {
    const result = wrapSelection('Benvenuto nel team', at(10, 13), '**', '**');
    expect(result.value).toBe('Benvenuto **nel** team');
    expect(result.selection).toEqual(at(12, 15));
  });

  it('removes the exact marker pair when the selection includes it', () => {
    const result = wrapSelection('Benvenuto **nel** team', at(10, 17), '**', '**');
    expect(result.value).toBe('Benvenuto nel team');
    expect(result.selection).toEqual(at(10, 13));
  });

  it('inserts the marker pair at the caret of an empty selection', () => {
    const result = wrapSelection('abc', at(1), '**', '**');
    expect(result.value).toBe('a****bc');
    expect(result.selection).toEqual(at(3));
  });

  it('wraps instead of unwrapping when the selection is shorter than the marker pair', () => {
    const result = wrapSelection('a**b', at(1, 3), '**', '**');
    expect(result.value).toBe('a******b');
    expect(result.value.slice(3, 5)).toBe('**');
    expect(result.value.slice(1, 3)).toBe('**');
    expect(result.value.slice(5, 7)).toBe('**');
    expect(result.selection).toEqual(at(3, 5));
    expect(result.value.slice(result.selection.start, result.selection.end)).toBe('**');
  });

  it('wraps with distinct open and close markers', () => {
    const result = wrapSelection('termine', at(0, 7), '[', '](https://esempio.it)');
    expect(result.value).toBe('[termine](https://esempio.it)');
    expect(result.selection).toEqual(at(1, 8));
  });
});

describe('prefixLines', () => {
  it('inserts the prefix at the caret line', () => {
    const result = prefixLines('prima riga\nseconda riga', at(2), '## ');
    expect(result.value).toBe('## prima riga\nseconda riga');
    expect(result.selection).toEqual(at(5));
  });

  it('removes the prefix when the caret line already has it', () => {
    const result = prefixLines('## prima riga\nseconda', at(2), '## ');
    expect(result.value).toBe('prima riga\nseconda');
    expect(result.selection).toEqual(at(0));
  });

  it('prefixes every meaningful line and preserves blank lines byte for byte', () => {
    const result = prefixLines('uno\n\ndue', at(0, 8), '- ');
    expect(result.value).toBe('- uno\n\n- due');
    expect(result.selection).toEqual(at(0, 12));
  });

  it('removes the prefix from every meaningful line when all of them have it', () => {
    const expected = 'uno\ndue';
    const result = prefixLines('- uno\n- due', at(0, 11), '- ');
    expect(result.value).toBe(expected);
    expect(result.selection).toEqual(at(0, expected.length));
    expect(result.value.slice(result.selection.start, result.selection.end)).toBe(expected);
  });

  it('adds the prefix when only some meaningful lines have it', () => {
    const result = prefixLines('- uno\ndue', at(0, 9), '- ');
    expect(result.value).toBe('- - uno\n- due');
  });

  it('leaves a selection over blank lines untouched', () => {
    const result = prefixLines('x\n\n\ny', at(2, 3), '- ');
    expect(result.value).toBe('x\n\n\ny');
    expect(result.selection).toEqual(at(2, 3));
  });

  it('inserts the prefix on the empty caret line between two lines', () => {
    const result = prefixLines('a\n\nb', at(2), '- ');
    expect(result.value).toBe('a\n- \nb');
    expect(result.value.slice(0, 2)).toBe('a\n');
    expect(result.value.slice(4)).toBe('\nb');
    expect(result.selection).toEqual(at(4));
  });

  it('keeps the caret after the prefix when it sits beyond the inserted markers', () => {
    const result = prefixLines('prima riga\nseconda riga', at(8), '## ');
    expect(result.value).toBe('## prima riga\nseconda riga');
    expect(result.selection).toEqual(at(11));
  });

  it('moves the caret back by the prefix length when removing it after the markers', () => {
    const result = prefixLines('## prima riga\nseconda', at(5), '## ');
    expect(result.value).toBe('prima riga\nseconda');
    expect(result.selection).toEqual(at(2));
  });
});

describe('numberedLines', () => {
  it('inserts the first marker at the caret line', () => {
    const result = numberedLines('voce', at(0));
    expect(result.value).toBe('1. voce');
    expect(result.selection).toEqual(at(3));
  });

  it('removes the marker from the caret line', () => {
    const result = numberedLines('1. voce', at(2));
    expect(result.value).toBe('voce');
    expect(result.selection).toEqual(at(0));
  });

  it('numbers every meaningful line incrementally and skips blank lines', () => {
    const result = numberedLines('uno\n\ndue', at(0, 8));
    expect(result.value).toBe('1. uno\n\n2. due');
    expect(result.selection).toEqual(at(0, 14));
  });

  it('removes the markers when every meaningful line has one', () => {
    const expected = 'uno\ndue';
    const result = numberedLines('1. uno\n2. due', at(0, 13));
    expect(result.value).toBe(expected);
    expect(result.selection).toEqual(at(0, expected.length));
    expect(result.value.slice(result.selection.start, result.selection.end)).toBe(expected);
  });

  it('renumbers lines that only partly carry markers', () => {
    const result = numberedLines('2. uno\nzzz', at(0, 10));
    expect(result.value).toBe('1. uno\n2. zzz');
  });

  it('keeps the caret after the marker when it sits beyond the inserted prefix', () => {
    const result = numberedLines('voce', at(2));
    expect(result.value).toBe('1. voce');
    expect(result.selection).toEqual(at(5));
  });

  it('moves the caret back by the marker length when removing it after the markers', () => {
    const result = numberedLines('1. voce', at(5));
    expect(result.value).toBe('voce');
    expect(result.selection).toEqual(at(2));
  });

  it('leaves a selection over blank lines untouched', () => {
    const result = numberedLines('x\n\n\ny', at(2, 3));
    expect(result.value).toBe('x\n\n\ny');
    expect(result.selection).toEqual(at(2, 3));
  });
});

describe('fenceSelection', () => {
  it('inserts an empty fenced block in an empty document with the caret inside', () => {
    const result = fenceSelection('', at(0));
    expect(result.value).toBe('```\n\n```');
    expect(result.selection).toEqual(at(4));
  });

  it('wraps the selected lines and keeps the selection on their content', () => {
    const result = fenceSelection('riga uno\nriga due', at(0, 17));
    expect(result.value).toBe('```\nriga uno\nriga due\n```');
    expect(result.selection).toEqual(at(4, 21));
  });

  it('wraps the current line of a caret in the middle of the document', () => {
    const result = fenceSelection('inizio\nblocco\nfine', at(8));
    expect(result.value).toBe('inizio\n```\nblocco\n```\nfine');
    expect(result.selection).toEqual(at(11, 17));
  });

  it('fences a non-empty document from a caret at its end', () => {
    const result = fenceSelection('inizio', at(6));
    expect(result.value).toBe('```\ninizio\n```');
    expect(result.selection).toEqual(at(4, 10));
  });
});

describe('linkSelection', () => {
  it('inserts a placeholder label and selects it on an empty selection', () => {
    const result = linkSelection('prompt: ', at(8), 'testo');
    expect(result.value).toBe('prompt: [testo](https://)');
    expect(result.selection).toEqual(at(9, 14));
  });

  it('wraps the selected text and selects the URL to complete', () => {
    const result = linkSelection('vedi fonte qui', at(5, 10), 'testo');
    expect(result.value).toBe('vedi [fonte](https://) qui');
    expect(result.selection).toEqual(at(13, 21));
  });
});

describe('half-open selection boundaries', () => {
  it('prefixLines leaves the unselected next line untouched when the selection ends at its start', () => {
    const result = prefixLines('uno\ndue', at(0, 4), '- ');
    expect(result.value).toBe('- uno\ndue');
    expect(result.value.slice(result.selection.start, result.selection.end)).toBe('- uno');
    expect(result.selection).toEqual(at(0, 5));
  });

  it('numberedLines leaves the unselected next line untouched when the selection ends at its start', () => {
    const result = numberedLines('uno\ndue', at(0, 4));
    expect(result.value).toBe('1. uno\ndue');
    expect(result.value.slice(result.selection.start, result.selection.end)).toBe('1. uno');
    expect(result.selection).toEqual(at(0, 6));
  });

  it('fenceSelection leaves the unselected next line untouched when the selection ends at its start', () => {
    const result = fenceSelection('uno\ndue', at(0, 4));
    expect(result.value).toBe('```\nuno\n```\ndue');
    expect(result.value.slice(result.selection.start, result.selection.end)).toBe('uno');
    expect(result.selection).toEqual(at(4, 7));
  });

  it('prefixLines inserts on the leading empty line at the caret 0 of a document starting with a newline', () => {
    const result = prefixLines('\nb', at(0), '- ');
    expect(result.value).toBe('- \nb');
    expect(result.selection).toEqual(at(2));
  });

  it('numberedLines inserts on the leading empty line at the caret 0 of a document starting with a newline', () => {
    const result = numberedLines('\nb', at(0));
    expect(result.value).toBe('1. \nb');
    expect(result.selection).toEqual(at(3));
  });

  it('fenceSelection fences the leading empty line at the caret 0 of a document starting with a newline', () => {
    const result = fenceSelection('\nb', at(0));
    expect(result.value).toBe('```\n\n```\nb');
    expect(result.selection).toEqual(at(4));
  });

  it('prefixLines inserts on the empty document caret', () => {
    const result = prefixLines('', at(0), '- ');
    expect(result.value).toBe('- ');
    expect(result.selection).toEqual(at(2));
  });

  it('numberedLines inserts on the empty document caret', () => {
    const result = numberedLines('', at(0));
    expect(result.value).toBe('1. ');
    expect(result.selection).toEqual(at(3));
  });

  it('prefixLines keeps the caret before the newline on the ending line', () => {
    const result = prefixLines('a\nb', at(1), '- ');
    expect(result.value).toBe('- a\nb');
    expect(result.selection).toEqual(at(3));
  });

  it('prefixLines keeps the caret after the newline on the following line', () => {
    const result = prefixLines('a\nb', at(2), '- ');
    expect(result.value).toBe('a\n- b');
    expect(result.selection).toEqual(at(4));
  });

  it('numberedLines keeps the caret before the newline on the ending line', () => {
    const result = numberedLines('a\nb', at(1));
    expect(result.value).toBe('1. a\nb');
    expect(result.selection).toEqual(at(4));
  });

  it('numberedLines keeps the caret after the newline on the following line', () => {
    const result = numberedLines('a\nb', at(2));
    expect(result.value).toBe('a\n1. b');
    expect(result.selection).toEqual(at(5));
  });

  it('fenceSelection fences the ending line for a caret before the newline', () => {
    const result = fenceSelection('a\nb', at(1));
    expect(result.value).toBe('```\na\n```\nb');
    expect(result.selection).toEqual(at(4, 5));
  });

  it('fenceSelection fences the following line for a caret after the newline', () => {
    const result = fenceSelection('a\nb', at(2));
    expect(result.value).toBe('a\n```\nb\n```');
    expect(result.selection).toEqual(at(6, 7));
  });

  it('prefixLines stops before the line that follows a selected blank line', () => {
    const result = prefixLines('a\n\nb', at(0, 3), '- ');
    expect(result.value).toBe('- a\n\nb');
    expect(result.value.slice(result.selection.start, result.selection.end)).toBe('- a\n');
    expect(result.selection).toEqual(at(0, 4));
  });

  it('numberedLines stops before the line that follows a selected blank line', () => {
    const result = numberedLines('a\n\nb', at(0, 3));
    expect(result.value).toBe('1. a\n\nb');
    expect(result.value.slice(result.selection.start, result.selection.end)).toBe('1. a\n');
    expect(result.selection).toEqual(at(0, 5));
  });

  it('fenceSelection stops before the line that follows a selected blank line', () => {
    const result = fenceSelection('a\n\nb', at(0, 3));
    expect(result.value).toBe('```\na\n\n```\nb');
    expect(result.value.slice(result.selection.start, result.selection.end)).toBe('a\n');
    expect(result.selection).toEqual(at(4, 6));
  });
});

describe('safePromptLink', () => {
  it.each([
    'javascript:alert(1)',
    'data:text/html,unsafe',
    'file:///etc/passwd',
    'vbscript:msgbox',
    '/relative',
    '//example.com',
    'not a url',
    '',
  ])('rejects the unsafe or relative url %s', (url) => {
    expect(safePromptLink(url)).toBeUndefined();
  });

  it.each(['https://example.com/docs?q=1', 'http://example.com/'])(
    'keeps the absolute web url %s',
    (url) => {
      expect(safePromptLink(url)).toBe(url);
    },
  );
});
