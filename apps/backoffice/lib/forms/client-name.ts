import { z } from 'zod';

import { rawText, requiredText, type SchemaText } from '@/lib/forms/validators';

// The seller corrects only a provisional profile's name; a registered one's is the customer's.
export function clientNameSchema(t: SchemaText = rawText) {
  return z.object({ name: requiredText(t, 'required') });
}

export type ClientNameValues = z.infer<ReturnType<typeof clientNameSchema>>;
