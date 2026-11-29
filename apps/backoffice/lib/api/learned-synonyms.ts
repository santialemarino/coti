import 'server-only';

import { apiRequest } from '@/lib/api/client';

interface LearnedSynonymRaw {
  id: string;
  term: string;
  support: number;
  product_id: string;
  product_code: string | null;
  product_name: string;
  last_seen_at: string;
}

export interface LearnedSynonym {
  id: string;
  term: string;
  support: number;
  productId: string;
  productCode: string | null;
  productName: string;
  lastSeenAt: string;
}

export async function getLearnedSynonyms(): Promise<LearnedSynonym[]> {
  const { items } = await apiRequest<{ items: LearnedSynonymRaw[] }>({
    path: '/v1/products/learned-synonyms',
  });
  return items.map((raw) => ({
    id: raw.id,
    // Shown as it is stored once approved: its whitespace tidied.
    term: raw.term.split(/\s+/).filter(Boolean).join(' '),
    support: raw.support,
    productId: raw.product_id,
    productCode: raw.product_code,
    productName: raw.product_name,
    lastSeenAt: raw.last_seen_at,
  }));
}
