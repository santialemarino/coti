'use client';

import { useCallback, useEffect, useMemo, useState, useTransition } from 'react';
import Image from 'next/image';
import Link from 'next/link';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import {
  FileSpreadsheetIcon,
  GraduationCapIcon,
  ImageIcon,
  LayersIcon,
  PackageOpenIcon,
  PencilIcon,
  PlusIcon,
  RotateCcwIcon,
  SearchXIcon,
  SparklesIcon,
  Trash2Icon,
} from 'lucide-react';
import { animate, useReducedMotion } from 'motion/react';
import { useTranslations } from 'next-intl';
import { toast } from 'sonner';

import {
  Badge,
  Button,
  Callout,
  Card,
  CardHeader,
  CardTitle,
  ConfirmDialog,
  Pagination,
  RowActionButton,
  SearchInput,
  Table,
  TableBody,
  TableCaption,
  TableCell,
  TableEmptyRow,
  TableHead,
  TableHeader,
  TableRow,
} from '@repo/ui/components';
import { EASE, MOTION } from '@repo/ui/lib';
import { ProductFormDialog } from '@/app/(protected)/settings/catalog/_components/product-form-dialog';
import { ProductRecommendationsDialog } from '@/app/(protected)/settings/catalog/_components/product-recommendations-dialog';
import {
  createProduct,
  deactivateProduct,
  reactivateProduct,
  updateProduct,
  uploadProductImage,
} from '@/app/(protected)/settings/catalog/actions';
import type { ProductValues } from '@/app/(protected)/settings/catalog/form-schema';
import { ROUTES } from '@/config/routes';
import { useApiErrorMessage } from '@/hooks/use-api-error-message';
import type { Branch } from '@/lib/api/branches';
import type { Product, ProductFamily, ProductPage } from '@/lib/api/products';
import { TEXT_FIELD_MAX_LENGTH } from '@/lib/constants/forms';

const PAGE_SIZE = 20;

interface ProductManagerProps {
  page: ProductPage;
  families: ProductFamily[];
  query: string;
  // Off, a product's IVA rate is not asked for: nothing is invoiced with it.
  invoicingEnabled: boolean;
  // The bulk-edit section's id, present only while there is a branch to import into.
  bulkEditTargetId?: string;
  // Where the alternative suggestions open, present only while there is a branch to price them at.
  suggestionsHref?: string;
  branches?: Branch[];
  activeBranchId?: string;
}

export function ProductManager({
  page,
  families,
  query,
  invoicingEnabled,
  bulkEditTargetId,
  suggestionsHref,
  branches,
  activeBranchId,
}: ProductManagerProps) {
  const router = useRouter();
  const pathname = usePathname();
  const searchParams = useSearchParams();
  const t = useTranslations('products');
  const tCommon = useTranslations('common');
  const reduced = useReducedMotion();
  const message = useApiErrorMessage('products');
  const [search, setSearch] = useState(query);
  const [form, setForm] = useState<{ mode: 'create' | 'edit'; product: Product | null } | null>(
    null,
  );
  const [recommendationProduct, setRecommendationProduct] = useState<Product | null>(null);
  const [deactivating, setDeactivating] = useState<Product | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [saving, startSave] = useTransition();
  const [removing, startRemove] = useTransition();
  const [reactivating, startReactivate] = useTransition();
  const busy = saving || removing || reactivating;
  const currentPage = Math.floor(page.offset / PAGE_SIZE) + 1;
  const pageCount = Math.max(1, Math.ceil(page.total / PAGE_SIZE));
  const familyNames = useMemo(
    () => new Map(families.map((family) => [family.id, family.name])),
    [families],
  );

  const navigate = useCallback(
    (nextPage: number, nextQuery = query) => {
      const params = new URLSearchParams(searchParams.toString());
      if (nextQuery) params.set('q', nextQuery);
      else params.delete('q');
      if (nextPage > 1) params.set('page', String(nextPage));
      else params.delete('page');
      const encoded = params.toString();
      router.replace(encoded ? `${pathname}?${encoded}` : pathname);
    },
    [pathname, query, router, searchParams],
  );

  useEffect(() => setSearch(query), [query]);

  useEffect(() => {
    const timeout = window.setTimeout(() => {
      if (search.trim() === query) return;
      navigate(1, search.trim());
    }, 300);
    return () => window.clearTimeout(timeout);
  }, [search, query, navigate]);

  function onSubmit(values: ProductValues, image: File | null) {
    const target = form;
    if (!target) return;
    setError(null);
    startSave(async () => {
      const result = target.product
        ? await updateProduct(target.product.id, values)
        : await createProduct(values);
      if (!result.ok || !result.productId) {
        setError(message(result.error));
        return;
      }
      if (image) {
        const payload = new FormData();
        payload.set('file', image);
        const upload = await uploadProductImage(result.productId, payload);
        if (!upload.ok) {
          setError(message(upload.error));
          if (!target.product) {
            setForm(null);
            router.refresh();
          }
          return;
        }
      }
      toast.success(t(target.mode === 'create' ? 'created' : 'updated', { name: values.name }));
      setForm(null);
      router.refresh();
    });
  }

  function onDeactivate() {
    const target = deactivating;
    if (!target) return;
    setError(null);
    startRemove(async () => {
      const result = await deactivateProduct(target.id);
      if (!result.ok) {
        setError(message(result.error));
        setDeactivating(null);
        return;
      }
      toast.success(t('deactivated', { name: target.name }));
      setDeactivating(null);
      router.refresh();
    });
  }

  function onReactivate(product: Product) {
    setError(null);
    startReactivate(async () => {
      const result = await reactivateProduct(product.id, valuesOf(product));
      if (!result.ok) {
        setError(message(result.error));
        return;
      }
      toast.success(t('reactivated', { name: product.name }));
      router.refresh();
    });
  }

  /*
   * Eased with motion rather than native smooth scrolling, whose curve and length the browser picks.
   * Focus lands on the section's heading afterwards, so a keyboard caller continues from there.
   */
  function jumpTo(targetId: string) {
    const target = document.getElementById(targetId);
    if (!target) return;
    const margin = Number.parseFloat(getComputedStyle(target).scrollMarginTop) || 0;
    // Held to the page's last scroll position, or the curve would run on past where the page stops.
    const bottom = document.documentElement.scrollHeight - window.innerHeight;
    const top = Math.min(target.getBoundingClientRect().top + window.scrollY - margin, bottom);
    animate(window.scrollY, top, {
      duration: reduced ? 0 : MOTION.slower,
      ease: EASE.inOutSoft,
      onUpdate: (y) => window.scrollTo(0, y),
      onComplete: () => target.querySelector<HTMLElement>('h2')?.focus({ preventScroll: true }),
    });
  }

  return (
    <Card className="gap-y-0 overflow-hidden py-0">
      <CardHeader className="flex-row flex-wrap items-center justify-between py-6 gap-3">
        <div className="flex items-center gap-x-3">
          <CardTitle className="text-heading-3">{t('title')}</CardTitle>
          <Badge tone="neutral">{t('total', { total: page.total })}</Badge>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" asChild>
            <Link href={ROUTES.catalogLearned}>
              <GraduationCapIcon aria-hidden="true" />
              {t('learnedSynonyms')}
            </Link>
          </Button>
          {suggestionsHref ? (
            <Button variant="outline" asChild>
              <Link href={suggestionsHref}>
                <SparklesIcon aria-hidden="true" />
                {t('suggestAlternatives')}
              </Link>
            </Button>
          ) : null}
          {bulkEditTargetId ? (
            <Button variant="outline" onClick={() => jumpTo(bulkEditTargetId)}>
              <FileSpreadsheetIcon aria-hidden="true" />
              {t('bulkEdit')}
            </Button>
          ) : null}
          <Button disabled={busy} onClick={() => setForm({ mode: 'create', product: null })}>
            <PlusIcon aria-hidden="true" />
            {t('add')}
          </Button>
        </div>
      </CardHeader>

      <div className="border-y border-border px-6 py-5">
        <SearchInput
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          onClear={() => setSearch('')}
          clearLabel={tCommon('form.clearSearch')}
          placeholder={t('search')}
          maxLength={TEXT_FIELD_MAX_LENGTH}
          containerClassName="w-full"
        />
      </div>

      {error ? (
        <Callout tone="danger" className="m-6 mb-0">
          {error}
        </Callout>
      ) : null}

      <Table>
        <TableCaption className="sr-only">{t('table.caption')}</TableCaption>
        <TableHeader>
          <TableRow>
            <TableHead kind="text">{t('table.product')}</TableHead>
            <TableHead kind="short">{t('table.code')}</TableHead>
            <TableHead kind="text">{t('table.family')}</TableHead>
            <TableHead kind="short">{t('table.unit')}</TableHead>
            <TableHead kind="status">{t('table.status')}</TableHead>
            <TableHead kind="actionsWide">{t('table.actions')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {page.items.length === 0 ? (
            <TableEmptyRow
              colSpan={6}
              icon={query ? SearchXIcon : PackageOpenIcon}
              title={t(query ? 'noResults.title' : 'empty.title')}
              description={t(query ? 'noResults.description' : 'empty.description')}
            />
          ) : (
            page.items.map((product) => (
              <TableRow key={product.id}>
                <TableCell>
                  <div className="flex items-center gap-x-3">
                    <span className="grid size-10 shrink-0 place-items-center overflow-hidden bg-muted rounded-lg text-foreground-subtle">
                      {product.imageUrl ? (
                        <Image
                          src={product.imageUrl}
                          alt=""
                          width={40}
                          height={40}
                          unoptimized
                          className="size-10 object-cover"
                        />
                      ) : (
                        <ImageIcon aria-hidden="true" className="size-4" />
                      )}
                    </span>
                    <span className="text-paragraph-sm-medium text-foreground">{product.name}</span>
                  </div>
                </TableCell>
                <TableCell
                  kind="short"
                  className={product.code ? undefined : 'text-foreground-subtle'}
                >
                  {product.code ?? '—'}
                </TableCell>
                <TableCell className={product.familyId ? undefined : 'text-foreground-subtle'}>
                  {product.familyId ? (familyNames.get(product.familyId) ?? '—') : '—'}
                </TableCell>
                <TableCell
                  kind="short"
                  className={product.unit ? undefined : 'text-foreground-subtle'}
                >
                  {product.unit ?? '—'}
                </TableCell>
                <TableCell kind="status">
                  <Badge tone={product.isActive ? 'success' : 'neutral'}>
                    {t(product.isActive ? 'status.active' : 'status.inactive')}
                  </Badge>
                </TableCell>
                <TableCell kind="actionsWide">
                  <div className="flex justify-center gap-x-1">
                    <RowActionButton
                      icon={LayersIcon}
                      label={t('recommendations.action')}
                      disabled={busy}
                      onClick={() => setRecommendationProduct(product)}
                    />
                    <RowActionButton
                      icon={PencilIcon}
                      label={t('edit.action')}
                      disabled={busy}
                      onClick={() => setForm({ mode: 'edit', product })}
                    />
                    {product.isActive ? (
                      <RowActionButton
                        icon={Trash2Icon}
                        label={t('deactivate.action')}
                        tone="danger"
                        disabled={busy}
                        onClick={() => setDeactivating(product)}
                      />
                    ) : (
                      <RowActionButton
                        icon={RotateCcwIcon}
                        label={t('reactivate.action')}
                        disabled={busy}
                        onClick={() => onReactivate(product)}
                      />
                    )}
                  </div>
                </TableCell>
              </TableRow>
            ))
          )}
        </TableBody>
      </Table>

      {page.total > PAGE_SIZE ? (
        <div className="border-t border-border px-6 py-4">
          <Pagination
            page={currentPage}
            pageCount={pageCount}
            onPageChange={(next) => navigate(next)}
            labels={{
              previous: tCommon('pagination.previous'),
              next: tCommon('pagination.next'),
              page: tCommon('pagination.label'),
            }}
          />
        </div>
      ) : null}

      <ProductFormDialog
        open={form !== null}
        onOpenChange={(open) => !open && !saving && setForm(null)}
        mode={form?.mode ?? 'create'}
        product={form?.product ?? null}
        families={families}
        invoicingEnabled={invoicingEnabled}
        pending={saving}
        onSubmit={onSubmit}
        branches={branches}
        activeBranchId={activeBranchId}
      />

      <ProductRecommendationsDialog
        open={recommendationProduct !== null}
        onOpenChange={(open) => !open && !saving && setRecommendationProduct(null)}
        product={recommendationProduct}
      />

      <ConfirmDialog
        open={deactivating !== null}
        onOpenChange={(open) => !open && !removing && setDeactivating(null)}
        entity={deactivating}
        title={t('deactivate.title')}
        description={(product) => t('deactivate.description', { name: product.name })}
        onConfirm={onDeactivate}
        pending={removing}
        labels={{
          confirm: t('deactivate.confirm'),
          pending: t('deactivate.confirming'),
          cancel: t('cancel'),
        }}
      />
    </Card>
  );
}

function valuesOf(product: Product): ProductValues {
  return {
    code: product.code ?? '',
    name: product.name,
    description: product.description ?? '',
    unit: product.unit ?? '',
    familyId: product.familyId ?? '',
    subgroupId: product.subgroupId ?? '',
    isActive: true,
    vatRate: product.vatRate,
    price: '',
    minPrice: '',
  };
}
