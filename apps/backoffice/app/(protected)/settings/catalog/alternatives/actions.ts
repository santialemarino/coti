'use server';

import { revalidatePath } from 'next/cache';
import { z } from 'zod';

import { ROUTES } from '@/config/routes';
import { apiRequest } from '@/lib/api/client';
import { errorCodeOf, type ApiErrorCode } from '@/lib/api/errors';
import { requireAdmin } from '@/lib/auth/session';

export type SuggestionType = 'ECONOMY' | 'PREMIUM';

interface SuggestedProductRaw {
  id: string;
  code: string | null;
  name: string;
  unit: string | null;
  price: string;
  currency: string;
}

interface SuggestionPageRaw {
  items: {
    product: SuggestedProductRaw;
    economy: SuggestedProductRaw | null;
    premium: SuggestedProductRaw | null;
  }[];
  reviewed: number;
  next_after: string | null;
}

export interface SuggestedProduct {
  id: string;
  code: string | null;
  name: string;
  unit: string | null;
  price: string;
  currency: string;
}

export interface AlternativeSuggestion {
  product: SuggestedProduct;
  economy: SuggestedProduct | null;
  premium: SuggestedProduct | null;
}

export interface AlternativeSuggestionPage {
  items: AlternativeSuggestion[];
  reviewed: number;
  nextAfter: string | null;
}

export type SuggestionResult =
  | { ok: true; page: AlternativeSuggestionPage }
  | { ok?: false; error: ApiErrorCode };

export interface SuggestionApproval {
  productId: string;
  type: SuggestionType;
  alternativeId: string;
}

export type ApprovalResult =
  | { ok: true; approved: number; skipped: number }
  | { ok?: false; error: ApiErrorCode };

const approvalSchema = z
  .array(
    z.object({
      productId: z.uuid(),
      type: z.enum(['ECONOMY', 'PREMIUM']),
      alternativeId: z.uuid(),
    }),
  )
  .min(1)
  .max(200);

function toSuggestedProduct(raw: SuggestedProductRaw): SuggestedProduct {
  return {
    id: raw.id,
    code: raw.code,
    name: raw.name,
    unit: raw.unit,
    price: raw.price,
    currency: raw.currency,
  };
}

export async function suggestAlternatives(
  branchId: string,
  after?: string,
): Promise<SuggestionResult> {
  await requireAdmin();
  if (!z.uuid().safeParse(branchId).success || (after && !z.uuid().safeParse(after).success)) {
    return { error: 'INVALID_BODY' };
  }
  try {
    const raw = await apiRequest<SuggestionPageRaw>({
      path: '/v1/products/alternative-suggestions',
      branchId,
      query: after ? { after } : undefined,
    });
    return {
      ok: true,
      page: {
        items: raw.items.map((item) => ({
          product: toSuggestedProduct(item.product),
          economy: item.economy ? toSuggestedProduct(item.economy) : null,
          premium: item.premium ? toSuggestedProduct(item.premium) : null,
        })),
        reviewed: raw.reviewed,
        nextAfter: raw.next_after,
      },
    };
  } catch (error) {
    return { error: errorCodeOf(error) };
  }
}

export async function approveAlternatives(
  branchId: string,
  approvals: SuggestionApproval[],
): Promise<ApprovalResult> {
  await requireAdmin();
  const parsed = approvalSchema.safeParse(approvals);
  if (!z.uuid().safeParse(branchId).success || !parsed.success) return { error: 'INVALID_BODY' };
  let result: { approved: number; skipped: unknown[] };
  try {
    result = await apiRequest({
      path: '/v1/products/alternative-suggestions/approve',
      method: 'POST',
      branchId,
      body: {
        items: parsed.data.map((approval) => ({
          product_id: approval.productId,
          type: approval.type,
          alternative_id: approval.alternativeId,
        })),
      },
    });
  } catch (error) {
    return { error: errorCodeOf(error) };
  }
  revalidatePath(ROUTES.catalogSettings);
  return { ok: true, approved: result.approved, skipped: result.skipped.length };
}
