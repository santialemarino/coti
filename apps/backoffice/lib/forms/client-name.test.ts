import { describe, expect, it } from 'vitest';

import { schemaText } from '@repo/vitest-config/schema-text';
import { clientNameSchema } from '@/lib/forms/client-name';

describe('clientNameSchema', () => {
  it('trims the name and refuses a blank or overlong one', () => {
    const schema = clientNameSchema(schemaText(true));
    expect(schema.parse({ name: '  Juan Pérez ' }).name).toBe('Juan Pérez');
    expect(schema.safeParse({ name: '   ' }).error?.issues.map((i) => i.message)).toEqual([
      'field:required',
    ]);
    expect(schema.safeParse({ name: 'x'.repeat(256) }).success).toBe(false);
  });
});
