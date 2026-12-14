<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import {
		activateCertificate,
		cancelCertificateActivation,
		deleteCertificate,
		downloadCertificate,
		getCertificates,
		renewCertificate,
		retryCertificateIssuance
	} from '$lib/api/services/certificates';
	import { getDynamicDNSEntries } from '$lib/api/services/dynamic-dns';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { reload } from '$lib/stores/api.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { Certificate } from '$lib/types/services/certificates';
	import type { DynamicDNSEntry } from '$lib/types/services/dynamic-dns';
	import { isAPIResponse } from '$lib/utils/http';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval } from 'runed';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Confirm from '../../Datacenter/Backups/Confirm.svelte';
	import Dot from '../../Datacenter/Backups/Dot.svelte';
	import type { Outcome } from '../../Datacenter/Backups/shared';
	import {
		actionError,
		issuing,
		recallCertificates,
		rememberCertificates,
		renewsFrom,
		statusOf,
		typeLabel,
		typeNote,
		when,
		type Action
	} from './certificates';
	import Details from './Details.svelte';
	import Editor from './Editor.svelte';

	let { hostname }: { hostname: string } = $props();

	type Dialog = { kind: 'create' } | { kind: 'details' | 'edit' | 'delete'; id: number };

	const host = untrack(() => hostname);
	const remembered = recallCertificates(host);
	const lifetime = new AbortController();

	let certificates = $state.raw<Certificate[] | null>(remembered?.certificates ?? null);
	let entries = $state.raw<DynamicDNSEntry[]>(remembered?.entries ?? []);
	let failed = $state(false);
	let loading = $state(false);
	let dialog = $state<Dialog | null>(null);
	let working = $state<string[]>([]);
	let now = $state(Date.now());
	let closed = false;
	let round = 0;

	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let modifyBlock = $derived(canModify ? '' : 'You can’t change certificates');
	let active = $derived(certificates?.find((certificate) => certificate.active) ?? null);
	let pending = $derived(certificates?.find((certificate) => certificate.pending) ?? null);
	let busy = $derived(certificates?.some(issuing) ?? false);
	let current = $derived(
		dialog && dialog.kind !== 'create'
			? (certificates?.find((certificate) => certificate.id === (dialog as { id: number }).id) ??
					null)
			: null
	);

	async function load() {
		const mine = ++round;
		loading = true;
		try {
			const [list, ddns] = await Promise.all([
				getCertificates(host, lifetime.signal).catch(() => null),
				getDynamicDNSEntries(host, lifetime.signal, true).catch(() => null)
			]);
			if (closed || mine !== round) return;
			if (Array.isArray(ddns)) entries = ddns;
			failed = !Array.isArray(list);
			if (Array.isArray(list)) certificates = list;
			if (certificates) rememberCertificates(host, { certificates, entries });
			now = Date.now();
		} finally {
			if (!closed && mine === round) loading = false;
		}
	}

	void load();
	useInterval(() => (busy ? 5_000 : 60_000), {
		callback: () => {
			if (storage.visible) void load();
			else now = Date.now();
		}
	});
	onDestroy(() => {
		closed = true;
		lifetime.abort();
	});

	async function run(
		certificate: Certificate,
		key: string,
		task: () => Promise<unknown>,
		done: string,
		fallback: string
	) {
		const tag = `${certificate.id}:${key}`;
		if (working.includes(tag)) return;
		working = [...working, tag];
		try {
			const result = await task().catch(() => null);
			if (closed) return;
			if (!result || (isAPIResponse(result) && result.status !== 'success')) {
				const problem = actionError(isAPIResponse(result) ? result : null, fallback);
				toast.error(problem.error, {
					description: problem.detail || undefined,
					position: 'bottom-center'
				});
				return;
			}
			toast.success(done, { position: 'bottom-center' });
			void load();
		} finally {
			working = working.filter((entry) => entry !== tag);
		}
	}

	async function download(certificate: Certificate) {
		const tag = `${certificate.id}:download`;
		if (working.includes(tag)) return;
		working = [...working, tag];
		try {
			const archive = await downloadCertificate(certificate.id, host).catch(() => null);
			if (closed) return;
			if (!(archive instanceof Blob) || !archive.size || !archive.type.includes('zip')) {
				const problem = actionError(
					isAPIResponse(archive) ? archive : null,
					'The certificate couldn’t be downloaded.'
				);
				toast.error(problem.error, {
					description: problem.detail || undefined,
					position: 'bottom-center'
				});
				return;
			}
			const url = URL.createObjectURL(archive);
			const link = Object.assign(document.createElement('a'), {
				href: url,
				download: `sylve-certificate-${certificate.id}.zip`,
				style: 'display:none'
			});
			document.body.appendChild(link);
			link.click();
			link.remove();
			URL.revokeObjectURL(url);
			toast.success(`Downloaded the certificate and private key for ${certificate.name}`, {
				position: 'bottom-center'
			});
		} finally {
			working = working.filter((entry) => entry !== tag);
			reload.auditLog = true;
		}
	}

	async function remove(certificate: Certificate): Promise<Outcome> {
		const result = await deleteCertificate(certificate.id, host).catch(() => null);
		if (result?.status === 'success') {
			toast.success(`Deleted ${certificate.name}`, { position: 'bottom-center' });
			void load();
			return { error: '' };
		}
		const problem = actionError(result, 'The certificate couldn’t be deleted.');
		return { error: problem.error, detail: problem.detail };
	}

	function waiting(certificate: Certificate, key: string): string {
		return working.includes(`${certificate.id}:${key}`) ? 'Working…' : '';
	}

	function actionsOf(certificate: Certificate): Action[] {
		const actions: Action[] = [];
		const status = statusOf(certificate, now);
		if (certificate.type !== 'system-default') {
			actions.push({
				id: 'delete',
				label: 'Delete',
				icon: 'icon-[lucide--trash-2]',
				destructive: true,
				blocked:
					modifyBlock ||
					(certificate.active
						? 'Sylve uses it. Switch to another certificate first.'
						: certificate.pending
							? 'Sylve switches to it at the next restart. Cancel that first.'
							: ''),
				run: () => (dialog = { kind: 'delete', id: certificate.id })
			});
		}
		actions.push({
			id: 'download',
			label: 'Download with Key',
			icon: 'icon-[lucide--download]',
			blocked: canModify
				? certificate.ready
					? waiting(certificate, 'download')
					: 'It hasn’t been issued yet'
				: 'You can’t download private keys',
			run: () => void download(certificate)
		});
		if (certificate.type !== 'system-default') {
			actions.push({
				id: 'edit',
				label: 'Edit…',
				icon: 'icon-[lucide--pencil]',
				blocked: modifyBlock,
				run: () => (dialog = { kind: 'edit', id: certificate.id })
			});
		}
		if (certificate.type === 'lets-encrypt' || certificate.type === 'sylve-managed') {
			if (
				certificate.type === 'sylve-managed' &&
				!certificate.ready &&
				certificate.issuanceStatus === 'failed'
			) {
				actions.push({
					id: 'retry',
					label: 'Try Again',
					icon: 'icon-[lucide--rotate-cw]',
					blocked: modifyBlock || waiting(certificate, 'retry'),
					run: () =>
						void run(
							certificate,
							'retry',
							() => retryCertificateIssuance(certificate.id, host),
							`Asked Sylve.app again for ${certificate.name}`,
							'The certificate couldn’t be requested again.'
						)
				});
			} else {
				actions.push({
					id: 'renew',
					label: 'Renew Now',
					icon: 'icon-[lucide--refresh-ccw]',
					blocked:
						modifyBlock ||
						waiting(certificate, 'renew') ||
						(!certificate.ready
							? 'It hasn’t been issued yet'
							: issuing(certificate)
								? 'A renewal is already running'
								: !certificate.renewable
									? `It can be renewed from ${when(renewsFrom(certificate))}`
									: ''),
					run: () =>
						void run(
							certificate,
							'renew',
							() => renewCertificate(certificate.id, host),
							certificate.type === 'sylve-managed'
								? `Asked Sylve.app to renew ${certificate.name}`
								: `Renewed ${certificate.name}`,
							'The certificate couldn’t be renewed.'
						)
				});
			}
		}
		if (certificate.pending) {
			actions.push({
				id: 'cancel',
				label: 'Cancel Switch',
				icon: 'icon-[lucide--undo-2]',
				blocked: modifyBlock || waiting(certificate, 'cancel'),
				run: () =>
					void run(
						certificate,
						'cancel',
						() => cancelCertificateActivation(certificate.id, host),
						`Sylve keeps using ${active?.name ?? 'its current certificate'}`,
						'The switch couldn’t be cancelled.'
					)
			});
		} else {
			actions.push({
				id: 'use',
				label: 'Use for Sylve',
				icon: 'icon-[lucide--shield-check]',
				blocked:
					modifyBlock ||
					waiting(certificate, 'use') ||
					(certificate.active
						? 'Sylve already uses it'
						: !certificate.ready
							? 'It hasn’t been issued yet'
							: status.tone === 'danger'
								? 'It isn’t valid right now'
								: ''),
				run: () =>
					void run(
						certificate,
						'use',
						() => activateCertificate(certificate.id, host),
						`Sylve switches to ${certificate.name} when it next restarts`,
						'The certificate couldn’t be chosen.'
					)
			});
		}
		return actions;
	}

	const helper = createColumnHelper<DataTableFeatures, Certificate>();
	const columns = helper.columns([
		helper.accessor((certificate) => `${certificate.name} ${certificate.domain}`, {
			id: 'name',
			header: 'Certificate',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((certificate) => typeLabel(certificate), {
			id: 'type',
			header: 'Type',
			cell: ({ row }) => renderSnippet(typeCell, row.original)
		}),
		helper.accessor((certificate) => certificate.notAfter ?? '', {
			id: 'status',
			header: 'Status',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(statusCell, row.original)
		}),
		helper.display({
			id: 'actions',
			header: () => renderSnippet(actionsHeader, undefined),
			cell: ({ row }) => renderSnippet(rowActions, row.original),
			enableSorting: false,
			enableGlobalFilter: false
		})
	]);
</script>

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet badges(certificate: Certificate)}
	{#if certificate.active}
		<span class="bg-muted shrink-0 rounded px-1.5 text-xs leading-5">In Use</span>
	{:else if certificate.pending}
		<span
			class="shrink-0 rounded border border-amber-500/50 px-1.5 text-xs leading-5 text-amber-700 dark:text-amber-400"
		>
			Next Restart
		</span>
	{/if}
{/snippet}

{#snippet nameCell(certificate: Certificate)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<span class="flex max-w-full min-w-0 items-center gap-1.5">
			<button
				type="button"
				class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
				aria-haspopup="dialog"
				onclick={() => (dialog = { kind: 'details', id: certificate.id })}
			>
				{certificate.name}
			</button>
			{@render badges(certificate)}
		</span>
		<span
			class="text-muted-foreground max-w-full truncate font-mono text-xs"
			title={certificate.domain}
		>
			{certificate.domain}
		</span>
	</div>
{/snippet}

{#snippet typeCell(certificate: Certificate)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate">{typeLabel(certificate)}</span>
		<span class="text-muted-foreground truncate text-xs">{typeNote(certificate)}</span>
	</div>
{/snippet}

{#snippet statusCell(certificate: Certificate)}
	{@const status = statusOf(certificate, now)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="flex min-w-0 items-center gap-2">
			<Dot tone={status.tone === 'busy' ? 'muted' : status.tone} busy={status.tone === 'busy'} />
			<span class="truncate">{status.label}</span>
		</span>
		{#if status.note}
			<span class="text-muted-foreground truncate pl-4 text-xs" title={status.note}>
				{status.note}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet rowActions(certificate: Certificate)}
	{@const actions = actionsOf(certificate)}
	{@const others = actions.filter((action) => !action.destructive).reverse()}
	{@const destructive = actions.filter((action) => action.destructive)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {certificate.name}"
						{...props}
					>
						<span class="icon-[lucide--ellipsis] size-5" aria-hidden="true"></span>
					</Button>
				{/snippet}
			</DropdownMenu.Trigger>
			<DropdownMenu.Content
				align="end"
				class="w-60"
				onCloseAutoFocus={(event) => {
					if (dialog) event.preventDefault();
				}}
			>
				<MenuAction
					label="Details"
					icon="icon-[lucide--info]"
					onSelect={() => (dialog = { kind: 'details', id: certificate.id })}
				/>
				{#each others as action (action.id)}
					<MenuAction
						label={action.label}
						icon={action.icon}
						blocked={action.blocked}
						onSelect={action.run}
					/>
				{/each}
				{#if destructive.length}
					<DropdownMenu.Separator />
					{#each destructive as action (action.id)}
						<MenuAction
							label={action.label}
							icon={action.icon}
							destructive
							blocked={action.blocked}
							onSelect={action.run}
						/>
					{/each}
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, Certificate>)}
	{@const certificate = row.original}
	{@const status = statusOf(certificate, now)}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(certificate)}
			<p class="text-muted-foreground truncate text-xs">
				{typeLabel(certificate)} · {status.label}
			</p>
		</div>
		{@render rowActions(certificate)}
	</div>
{/snippet}

<svelte:head><title>Certificates · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[lucide--shield-check] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Services</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Certificates</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			<BlockedButton
				label="New Certificate"
				icon="icon-[lucide--plus]"
				reason={certificates === null ? 'Loading…' : modifyBlock}
				onclick={() => (dialog = { kind: 'create' })}
			/>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading}
				onclick={() => void load()}
				aria-label="Refresh certificates"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={loading}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>

	{#if failed}
		<div
			class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="status"
		>
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">The certificates couldn’t be loaded.</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}>
				Try Again
			</Button>
		</div>
	{/if}
	{#if pending}
		{@const cancel = actionsOf(pending).find((action) => action.id === 'cancel')}
		<div
			class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="status"
		>
			<span
				class="icon-[lucide--rotate-ccw] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">
				Sylve switches from <span class="font-medium"
					>{active?.name ?? 'its current certificate'}</span
				>
				to <span class="font-medium">{pending.name}</span> when it next restarts.
			</p>
			{#if cancel}
				<BlockedButton
					label="Cancel Switch"
					icon="icon-[lucide--undo-2]"
					variant="outline"
					reason={cancel.blocked}
					onclick={cancel.run}
				/>
			{/if}
		</div>
	{/if}
	{#if active && statusOf(active, now).tone === 'danger'}
		<div
			class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border border-destructive/40 px-4 py-3 text-sm"
			role="alert"
		>
			<span class="icon-[lucide--shield-alert] text-destructive size-4 shrink-0" aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">
				The certificate Sylve uses, <span class="font-medium">{active.name}</span>, isn’t valid ({statusOf(
					active,
					now
				).label.toLowerCase()}). Browsers will refuse the connection.
			</p>
		</div>
	{/if}
	<DataTable
		data={certificates ?? []}
		{columns}
		getRowId={(certificate) => String(certificate.id)}
		getRowLabel={(certificate) => certificate.name}
		initialSorting={[{ id: 'name', desc: false }]}
		initialPageSize={50}
		pageSizeOptions={[25, 50, 100]}
		columnWidths={{ type: '11rem', status: '14rem', actions: '3.5rem' }}
		columnClasses={{ actions: 'pr-3' }}
		loading={certificates === null && !failed}
		searchPlaceholder="Search certificates or domains…"
		fullWidthSearch
		emptyMessage="No certificates yet."
		{mobileRow}
	/>
</div>

{#if dialog?.kind === 'create' && certificates}
	<Editor
		hostname={host}
		{certificates}
		{entries}
		onClose={() => (dialog = null)}
		onSaved={() => void load()}
	/>
{:else if dialog && current && certificates}
	{@const certificate = current}
	{#if dialog.kind === 'details'}
		<Details {certificate} {now} actions={actionsOf(certificate)} onClose={() => (dialog = null)} />
	{:else if dialog.kind === 'edit'}
		<Editor
			hostname={host}
			{certificates}
			{entries}
			{certificate}
			onClose={() => (dialog = null)}
			onSaved={() => void load()}
		/>
	{:else if dialog.kind === 'delete'}
		<Confirm
			title="Delete {certificate.name}?"
			icon="icon-[lucide--trash-2]"
			action="Delete Certificate"
			busy="Deleting…"
			destructive
			onConfirm={() => remove(certificate)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				<span class="text-foreground font-semibold break-all">{certificate.name}</span>
				({certificate.domain}) and its private key are deleted from this node.
			</span>
			{#if certificate.type === 'sylve-managed' || certificate.type === 'lets-encrypt'}
				<span class="block">It stops renewing. You can request a new one later.</span>
			{/if}
		</Confirm>
	{/if}
{/if}
