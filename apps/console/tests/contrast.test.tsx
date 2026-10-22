import { readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { Card, CardHeader } from '@/components/ui/card';
import { Input } from '@/components/ui/input';

const packageRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const globalsCss = readFileSync(path.join(packageRoot, 'src', 'app', 'globals.css'), 'utf8');

function themeColor(name: string): string {
  const match = new RegExp(`--color-${name}:\\s*(#[0-9a-f]{6});`).exec(globalsCss);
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

describe('rendered contrast pairs', () => {
  it('keeps the empty input boundary at or above 3:1 against the input surface', () => {
    expect(contrastRatio(themeColor('field-border'), themeColor('surface'))).toBeGreaterThanOrEqual(
      3,
    );
  });

  it('keeps the empty input boundary at or above 3:1 against the page background', () => {
    expect(contrastRatio(themeColor('field-border'), themeColor('page'))).toBeGreaterThanOrEqual(3);
  });

  it('keeps input text at or above 4.5:1 on the input surface', () => {
    expect(contrastRatio(themeColor('ink'), themeColor('surface'))).toBeGreaterThanOrEqual(4.5);
  });

  it('keeps the input placeholder text at or above 4.5:1 on the input surface', () => {
    render(<Input aria-label="Email" />);

    const inputClass = screen.getByRole('textbox').className;
    expect(inputClass).toContain('placeholder:text-ink-muted');
    expect(inputClass).not.toContain('placeholder:text-ink-muted/');
    expect(contrastRatio(themeColor('ink-muted'), themeColor('surface'))).toBeGreaterThanOrEqual(
      4.5,
    );
  });

  it('keeps the primary button label at or above 4.5:1 on the accent fill', () => {
    expect(contrastRatio('#ffffff', themeColor('accent'))).toBeGreaterThanOrEqual(4.5);
  });

  it('keeps the focus ring at or above 3:1 against every adjacent surface', () => {
    for (const adjacent of ['page', 'surface', 'surface-muted']) {
      expect(contrastRatio(themeColor('accent'), themeColor(adjacent))).toBeGreaterThanOrEqual(3);
    }
  });

  it('keeps the invalid input border at or above 3:1 against the input surface', () => {
    expect(contrastRatio(themeColor('danger'), themeColor('surface'))).toBeGreaterThanOrEqual(3);
  });
});

describe('semantic border tokens', () => {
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
