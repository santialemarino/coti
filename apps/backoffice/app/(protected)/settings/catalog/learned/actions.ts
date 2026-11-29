'use server';

import { revalidatePath } from 'next/cache';
import { z } from 'zod';

import { ROUTES } from '@/config/routes';
import { apiRequest } from '@/lib/api/client';
import { errorCodeOf, type ApiErrorCode } from '@/lib/api/errors';
import { requireAdmin } from '@/lib/auth/session';

export interface LearnedSynonymResult {
  ok?: true;
  error?: ApiErrorCode;
}

async function settle(id: string, action: 'approve' | 'dismiss'): Promise<LearnedSynonymResult> {
  await requireAdmin();
  if (!z.uuid().safeParse(id).success) return { error: 'INVALID_BODY' };
  try {
    await apiRequest({ path: `/v1/products/learned-synonyms/${id}/${action}`, method: 'POST' });
  } catch (error) {
    return { error: errorCodeOf(error) };
  }
  revalidatePath(ROUTES.catalogLearned);
  return { ok: true };
}

export async function approveLearnedSynonym(id: string): Promise<LearnedSynonymResult> {
  return settle(id, 'approve');
}

export async function dismissLearnedSynonym(id: string): Promise<LearnedSynonymResult> {
  return settle(id, 'dismiss');
}
