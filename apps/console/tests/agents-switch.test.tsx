import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { useState } from 'react';
import { AgentSwitch } from '@/components/agents/agent-switch';
import { renderWithProviders } from './helpers';

function Harness({
  initial = false,
  onCheckedChange = vi.fn(),
}: {
  initial?: boolean;
  onCheckedChange?: (checked: boolean) => void;
}) {
  const [checked, setChecked] = useState(initial);
  return (
    <AgentSwitch
      id="agent-write-knowledge"
      label="Può scrivere la wiki"
      checked={checked}
      onCheckedChange={(next) => {
        setChecked(next);
        onCheckedChange(next);
      }}
    />
  );
}

function switchControl() {
  return screen.getByRole('switch', { name: 'Può scrivere la wiki' });
}

describe('AgentSwitch', () => {
  it('renders a labelled switch with checked semantics and toggles on click', async () => {
    const user = userEvent.setup();
    const onCheckedChange = vi.fn();
    renderWithProviders(<Harness onCheckedChange={onCheckedChange} />);

    expect(switchControl()).toHaveAttribute('aria-checked', 'false');
    await user.click(switchControl());
    expect(onCheckedChange).toHaveBeenLastCalledWith(true);
    expect(switchControl()).toHaveAttribute('aria-checked', 'true');

    await user.click(switchControl());
    expect(onCheckedChange).toHaveBeenLastCalledWith(false);
    expect(switchControl()).toHaveAttribute('aria-checked', 'false');
  });

  it('toggles with the space and enter keys', async () => {
    const user = userEvent.setup();
    const onCheckedChange = vi.fn();
    renderWithProviders(<Harness onCheckedChange={onCheckedChange} />);

    switchControl().focus();
    await user.keyboard(' ');
    expect(onCheckedChange).toHaveBeenLastCalledWith(true);

    await user.keyboard('{Enter}');
    expect(onCheckedChange).toHaveBeenLastCalledWith(false);
  });

  it('extends the hit area to the whole label at 44px with a visible focus ring', () => {
    renderWithProviders(<Harness />);
    const control = switchControl();
    expect(control.tagName).toBe('BUTTON');
    expect(control.className).toContain('min-h-11');
    expect(control).toHaveTextContent('Può scrivere la wiki');
    expect(control.className).toContain('focus-visible:ring-2');
    expect(control.className).toContain('focus-visible:ring-accent');
    expect(control.querySelector('[aria-hidden="true"]')).not.toBeNull();
  });

  it('follows the native disabled state of a busy fieldset', async () => {
    const user = userEvent.setup();
    const onCheckedChange = vi.fn();
    renderWithProviders(
      <fieldset disabled>
        <Harness onCheckedChange={onCheckedChange} />
      </fieldset>,
    );

    expect(switchControl()).toBeDisabled();
    await user.click(switchControl());
    expect(onCheckedChange).not.toHaveBeenCalled();
    expect(switchControl()).toHaveAttribute('aria-checked', 'false');
  });

  it('shows the checked state without relying on colour alone', () => {
    renderWithProviders(<Harness initial />);
    const control = switchControl();
    expect(control).toHaveAttribute('aria-checked', 'true');
    const track = control.querySelector('[aria-hidden="true"] span');
    expect(track?.className).toContain('translate-x-5');
  });
});
