import 'server-only';

import { unstable_rethrow } from 'next/navigation';

import { apiRequest } from '@/lib/api/client';
import {
  mapInvoicePreview,
  type InvoicePreview,
  type InvoicePreviewRaw,
} from '@/lib/api/invoicing';
import {
  mapComboSuggestion,
  type ComboSuggestion,
  type ComboSuggestionRaw,
} from '@/lib/api/rfqs-client';

export async function getInitialComboSuggestions(
  quoteId: string,
  branchId: string,
): Promise<ComboSuggestion[] | null> {
  try {
    const data = await apiRequest<{ items: ComboSuggestionRaw[] }>({
      path: `/v1/quotes/${encodeURIComponent(quoteId)}/combo-suggestions`,
      branchId,
    });
    return data.items.map(mapComboSuggestion);
  } catch (error) {
    unstable_rethrow(error);
    return null;
  }
}

export async function getInitialInvoicePreview(
  quoteId: string,
  branchId: string,
): Promise<InvoicePreview | null> {
  try {
    return mapInvoicePreview(
      await apiRequest<InvoicePreviewRaw>({
        path: `/v1/quotes/${encodeURIComponent(quoteId)}/invoice`,
        branchId,
      }),
    );
  } catch (error) {
    unstable_rethrow(error);
    return null;
  }
}
