import { readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { Button } from '@/components/ui/button';
import { Card, CardHeader } from '@/components/ui/card';
import { Input } from '@/components/ui/input';

const packageRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const globalsCss = readFileSync(path.join(packageRoot, 'src', 'app', 'globals.css'), 'utf8');

const darkThemeCss = globalsCss.match(/\[data-console-theme='dark'\]\s*\{([^}]+)\}/)?.[1];
if (darkThemeCss === undefined) {
  throw new Error('Missing scoped dark console theme');
}

function themeColor(name: string, css = globalsCss): string {
  const match = new RegExp(`--color-${name}:\\s*(#[0-9a-f]{6});`).exec(css);
  if (match?.[1] === undefined) {
    throw new Error(`missing theme token --color-${name}`);
  }
  return match[1];
}

function channelLuminance(channel: number): number {
  const value = channel / 255;
  return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
}

function relativeLuminance(hex: string): number {
  const red = channelLuminance(Number.parseInt(hex.slice(1, 3), 16));
  const green = channelLuminance(Number.parseInt(hex.slice(3, 5), 16));
  const blue = channelLuminance(Number.parseInt(hex.slice(5, 7), 16));
  return 0.2126 * red + 0.7152 * green + 0.0722 * blue;
}

function contrastRatio(foreground: string, background: string): number {
  const foregroundLuminance = relativeLuminance(foreground);
  const backgroundLuminance = relativeLuminance(background);
  const lighter = Math.max(foregroundLuminance, backgroundLuminance) + 0.05;
  const darker = Math.min(foregroundLuminance, backgroundLuminance) + 0.05;
  return lighter / darker;
}

describe.each([
  ['light', globalsCss],
  ['dark', darkThemeCss],
] as const)('%s theme contrast pairs', (_theme, css) => {
  const color = (name: string) => themeColor(name, css);
  it('keeps the empty input boundary at or above 3:1 against the input surface', () => {
    expect(contrastRatio(color('field-border'), color('surface'))).toBeGreaterThanOrEqual(3);
  });

  it('keeps the empty input boundary at or above 3:1 against the page background', () => {
    expect(contrastRatio(color('field-border'), color('page'))).toBeGreaterThanOrEqual(3);
  });

  it('keeps input text at or above 4.5:1 on the input surface', () => {
    expect(contrastRatio(color('ink'), color('surface'))).toBeGreaterThanOrEqual(4.5);
  });

  it('keeps the input placeholder text at or above 4.5:1 on the input surface', () => {
    render(<Input aria-label="Email" />);

    const inputClass = screen.getByRole('textbox').className;
    expect(inputClass).toContain('placeholder:text-ink-muted');
    expect(inputClass).not.toContain('placeholder:text-ink-muted/');
    expect(contrastRatio(color('ink-muted'), color('surface'))).toBeGreaterThanOrEqual(4.5);
  });

  it('keeps the primary button label at or above 4.5:1 on the accent fill', () => {
    render(<Button>Continua</Button>);
    expect(screen.getByRole('button', { name: 'Continua' })).toHaveClass(
      'bg-accent-fill',
      'hover:bg-accent-fill-strong',
    );
    expect(contrastRatio(color('accent-contrast'), color('accent-fill'))).toBeGreaterThanOrEqual(
      4.5,
    );
  });

  it('keeps action, brand and status labels legible on their semantic fills', () => {
    for (const [foreground, background] of [
      ['accent-contrast', 'accent-fill-strong'],
      ['accent-mark-contrast', 'accent-mark'],
      ['danger-contrast', 'danger'],
      ['danger', 'danger-soft'],
      ['success', 'success-soft'],
      ['accent', 'accent-soft'],
      ['accent', 'page'],
      ['accent', 'surface'],
      ['accent-strong', 'accent-soft'],
      ['ink-muted', 'surface-muted'],
    ] as const) {
      expect(contrastRatio(color(foreground), color(background))).toBeGreaterThanOrEqual(4.5);
    }
  });

  it('keeps the focus ring at or above 3:1 against every adjacent surface', () => {
    for (const adjacent of ['page', 'surface', 'surface-muted']) {
      expect(contrastRatio(color('accent'), color(adjacent))).toBeGreaterThanOrEqual(3);
    }
  });

  it('keeps the invalid input border at or above 3:1 against the input surface', () => {
    expect(contrastRatio(color('danger'), color('surface'))).toBeGreaterThanOrEqual(3);
  });
});

describe('semantic border tokens', () => {
  it('separates readable light accent text from the Envai app action fill', () => {
    expect(themeColor('accent')).toBe('#b54714');
    expect(themeColor('accent-fill')).toBe('#f37838');
    expect(themeColor('accent-contrast')).toBe('#09090b');
    expect(themeColor('page', darkThemeCss)).toBe('#09090b');
    expect(themeColor('surface', darkThemeCss)).toBe('#18181b');
  });

  it('keeps the field border distinct from the decorative border', () => {
    expect(themeColor('field-border')).not.toBe(themeColor('border'));
  });

  it('uses the field border token on inputs', () => {
    render(<Input aria-label="Email" />);

    expect(screen.getByRole('textbox').className).toContain('border-field-border');
  });

  it('leaves the decorative card divider on the decorative border token', () => {
    render(
      <Card data-testid="card">
        <CardHeader>Identità</CardHeader>
      </Card>,
    );

    expect(screen.getByTestId('card').className).toContain('border-border');
  });
});
