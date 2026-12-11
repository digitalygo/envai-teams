import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createRef, useState } from 'react';
import { describe, expect, it } from 'vitest';
import { PasswordInput } from '@/components/ui/password-input';

function ControlledPasswordInput(props: { autoComplete?: string }) {
  const [value, setValue] = useState('');
  return (
    <div>
      <label htmlFor="password">Password</label>
      <PasswordInput
        id="password"
        name="password"
        showLabel="Mostra password"
        hideLabel="Nascondi password"
        autoComplete={props.autoComplete}
        value={value}
        onChange={(event) => setValue(event.target.value)}
      />
    </div>
  );
}

describe('PasswordInput', () => {
  it('starts hidden with an accessible show toggle that is not a submit button', () => {
    render(<ControlledPasswordInput />);

    const input = screen.getByLabelText('Password');
    const toggle = screen.getByRole('button', { name: 'Mostra password' });
    expect(input).toHaveAttribute('type', 'password');
    expect(toggle).toHaveAttribute('type', 'button');
    expect(toggle).toHaveAttribute('aria-pressed', 'false');
  });

  it('reveals the password on activation and hides it again, preserving the value', async () => {
    const user = userEvent.setup();
    render(<ControlledPasswordInput />);

    const input = screen.getByLabelText('Password');
    await user.type(input, 'secret-value');
    await user.click(screen.getByRole('button', { name: 'Mostra password' }));

    expect(input).toHaveAttribute('type', 'text');
    expect(input).toHaveValue('secret-value');
    expect(screen.getByRole('button', { name: 'Nascondi password' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );

    await user.click(screen.getByRole('button', { name: 'Nascondi password' }));

    expect(input).toHaveAttribute('type', 'password');
    expect(input).toHaveValue('secret-value');
    expect(screen.getByRole('button', { name: 'Mostra password' })).toHaveAttribute(
      'aria-pressed',
      'false',
    );
  });

  it('toggles from the keyboard with Enter and Space', async () => {
    const user = userEvent.setup();
    render(<ControlledPasswordInput />);

    const toggle = screen.getByRole('button', { name: 'Mostra password' });
    toggle.focus();
    expect(toggle).toHaveFocus();
    await user.keyboard('{Enter}');
    expect(screen.getByRole('button', { name: 'Nascondi password' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );

    await user.keyboard(' ');
    expect(screen.getByRole('button', { name: 'Mostra password' })).toHaveAttribute(
      'aria-pressed',
      'false',
    );
  });

  it('keeps pasted values through the visibility toggle', async () => {
    const user = userEvent.setup();
    render(<ControlledPasswordInput />);

    const input = screen.getByLabelText('Password');
    await user.click(input);
    await user.paste('pasted-secret');

    expect(input).toHaveValue('pasted-secret');
    await user.click(screen.getByRole('button', { name: 'Mostra password' }));
    expect(screen.getByLabelText('Password')).toHaveValue('pasted-secret');
    expect(screen.getByLabelText('Password')).toHaveAttribute('type', 'text');
  });

  it('offers a 44px hit target with a visible keyboard focus ring', () => {
    render(<ControlledPasswordInput />);

    const toggle = screen.getByRole('button', { name: 'Mostra password' });
    expect(toggle.className).toContain('size-11');
    expect(toggle.className).toContain('focus-visible:ring-2');
  });

  it('forwards the ref and the autocomplete hint to the input', () => {
    const inputRef = createRef<HTMLInputElement>();
    render(
      <div>
        <label htmlFor="password">Password</label>
        <PasswordInput
          id="password"
          name="password"
          showLabel="Mostra password"
          hideLabel="Nascondi password"
          autoComplete="current-password"
          ref={inputRef}
        />
      </div>,
    );

    expect(inputRef.current).toBeInstanceOf(HTMLInputElement);
    expect(screen.getByLabelText('Password')).toHaveAttribute('autocomplete', 'current-password');
    expect(screen.getByLabelText('Password')).toHaveAttribute('name', 'password');
  });
});
