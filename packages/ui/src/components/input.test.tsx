import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { Input } from './input';

describe('Input fit', () => {
  it('sizes editable figures from the displayed value without adding an accessible element', () => {
    const { container, rerender } = render(
      <Input fit aria-label="Quantity" value="10,00" suffix="m" readOnly />,
    );
    const sizer = () => container.querySelector('[data-slot="input-sizer"]');
    expect(sizer()?.textContent).toBe('10,00');
    expect(sizer()?.getAttribute('aria-hidden')).toBe('true');
    expect(sizer()?.classList.contains('pr-2')).toBe(true);
    expect(screen.getByRole('textbox', { name: 'Quantity' }).classList.contains('pr-2')).toBe(true);
    rerender(<Input fit aria-label="Quantity" value="" placeholder="0,00" readOnly />);
    expect(sizer()?.textContent).toBe('0,00');
    rerender(<Input aria-label="Quantity" value="10,00" readOnly />);
    expect(sizer()).toBeNull();
  });

  it('excludes passwords from sizing text', () => {
    const { container } = render(<Input fit type="password" value="secret" readOnly />);
    expect(container.querySelector('[data-slot="input-sizer"]')).toBeNull();
    expect(container.textContent).not.toContain('secret');
  });
});
