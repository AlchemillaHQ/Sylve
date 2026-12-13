<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createDHCPLease, modifyDHCPLease } from '$lib/api/network/dhcp';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { DHCPRange, DHCPStaticLease } from '$lib/types/network/dhcp';
	import type { NetworkObject } from '$lib/types/network/object';
	import { isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../../Shares/shared';
	import {
		FAMILY_LABEL,
		identityObjects,
		ipObjects,
		leaseDraft,
		leaseFieldError,
		leaseProblems,
		leaseRequest,
		poolSuggestion,
		rangeMode,
		rangeSwitchKey,
		requestError,
		subnetLabel,
		switchSubnets,
		type DHCPSwitch,
		type LeaseDraft,
		type LeaseField,
		type Target
	} from '../dhcp';
	import { typing } from '../../../typing.svelte';

	let {
		hostname,
		lease,
		preset,
		ranges,
		switches,
		objects,
		readOnly = false,
		onClose,
		onSaved
	}: {
		hostname: string;
		lease?: DHCPStaticLease;
		preset?: LeaseDraft;
		ranges: DHCPRange[];
		switches: DHCPSwitch[];
		objects: NetworkObject[];
		readOnly?: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const lifetime = new AbortController();
	const saved = untrack(() => lease);
	const initial: LeaseDraft = $state.snapshot(untrack(() => preset)) ?? leaseDraft(saved);

	let draft = $state<LeaseDraft>(structuredClone(initial));
	let touched = $state<Partial<Record<LeaseField, boolean>>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let serverErrors = $state<Partial<Record<LeaseField, { message: string; value: string }>>>({});
	let locked = $derived(saving || readOnly);
	let known = $derived(
		new Map(
			[saved?.ipObject, saved?.macObject, saved?.duidObject, ...objects]
				.filter((object): object is NetworkObject => Boolean(object))
				.map((object) => [object.id, object])
		)
	);
	let range = $derived(ranges.find((candidate) => candidate.id === draft.rangeId));
	let selectedSwitch = $derived(
		range ? switches.find((sw) => sw.key === rangeSwitchKey(range)) : undefined
	);
	let issues = $derived.by(() => {
		const problems = leaseProblems(draft, range, selectedSwitch, known);
		if (draft.rangeId !== null && !range && ranges.length) problems.range = 'It no longer exists';
		return problems;
	});
	let valid = $derived(Object.values(issues).every((issue) => !issue));
	let changed = $derived(
		!saved ||
			JSON.stringify(leaseRequest(draft, range)) !==
				JSON.stringify(
					leaseRequest(
						initial,
						ranges.find((r) => r.id === initial.rangeId)
					)
				)
	);
	let identityLabel = $derived(range?.type === 'ipv6' ? 'DUID' : 'MAC Address');
	let ipHint = $derived.by(() => {
		if (!range) return 'The address the client always gets. Choose a range first.';
		const subnets = switchSubnets(selectedSwitch, range.type).map(subnetLabel).join(', ');
		const pool = range.startIp ? ` The pool is ${range.startIp} – ${range.endIp}.` : '';
		return `The address the client always gets. It must be in the switch’s subnet${subnets ? `, ${subnets}` : ''}.${pool} An address outside the pool is never handed to anyone else.`;
	});

	onDestroy(() => lifetime.abort());

	function rangeLabel(candidate: DHCPRange): string {
		const sw = switches.find((entry) => entry.key === rangeSwitchKey(candidate));
		const name =
			sw?.name ??
			candidate.standardSwitch?.name ??
			candidate.manualSwitch?.name ??
			'Missing Switch';
		return `${name} · ${FAMILY_LABEL[candidate.type]}`;
	}

	function fieldValue(field: LeaseField): string {
		const values: Record<LeaseField, unknown> = {
			range: draft.rangeId,
			hostname: [draft.rangeId, draft.hostname.trim()],
			identity: [draft.rangeId, draft.identity],
			ip: [draft.rangeId, draft.ip],
			comments: draft.comments
		};
		return JSON.stringify(values[field]);
	}

	function problem(field: LeaseField): string {
		const server = serverErrors[field];
		if (server && server.value === fieldValue(field)) return server.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched[field] && issue !== 'Required' ? issue : '';
	}

	function setRange(value: string) {
		const next = ranges.find((candidate) => candidate.id === Number(value));
		if (next && range && next.type !== range.type) {
			draft.identity = { value: '' };
			draft.ip = { value: '' };
		}
		draft.rangeId = next?.id ?? null;
		touched.range = true;
	}

	function reset() {
		draft = structuredClone(initial);
		touched = {};
		attempted = false;
		saveError = '';
		serverErrors = {};
	}

	function submit(event: SubmitEvent) {
		event.preventDefault();
		if (readOnly) return;
		attempted = true;
		if (saving || !valid || !changed) return;
		void save();
	}

	async function save() {
		saving = true;
		saveError = '';
		const payload = leaseRequest(draft, range);
		const fallback = saved
			? 'The reservation couldn’t be saved.'
			: 'The reservation couldn’t be added.';
		try {
			const options = { hostname, signal: lifetime.signal };
			const response = saved
				? await modifyDHCPLease(saved.id, payload, options)
				: await createDHCPLease(payload, options);
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(saved ? `${payload.hostname} saved` : `${payload.hostname} reserved`, {
					position: 'bottom-center'
				});
				onSaved();
				onClose();
				return;
			}
			if (errorCode(response) === 'dhcp_lease_not_found') {
				toast.error(`${payload.hostname} no longer exists.`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			const detail = leaseFieldError(response);
			if (detail) {
				serverErrors[detail.field] = { message: detail.message, value: fieldValue(detail.field) };
			} else {
				saveError = requestError(response, fallback);
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			saveError = fallback;
		} finally {
			if (!lifetime.signal.aborted) saving = false;
		}
	}
</script>

{#snippet hint(label: string, description: string)}
	{@const helpId = `${id}-${label.toLowerCase().replace(/[^a-z0-9]+/g, '-')}-help`}
	<span id={helpId} class="sr-only">{description}</span>
	<Tooltip.Root delayDuration={150}>
		<Tooltip.Trigger
			type="button"
			aria-label="Help for {label}"
			aria-describedby={helpId}
			class="text-muted-foreground hover:text-foreground focus-visible:ring-ring inline-flex size-5 shrink-0 items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none"
		>
			<span class="icon-[lucide--circle-help] size-3.5" aria-hidden="true"></span>
		</Tooltip.Trigger>
		<Tooltip.Content
			side="top"
			align="end"
			sideOffset={6}
			class="z-60 max-w-72 text-left leading-5"
		>
			{description}
		</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

{#snippet header(field: LeaseField, text: string, help: string, labelFor?: string)}
	{@const error = problem(field)}
	<div class="flex min-h-5 items-center justify-between gap-2">
		<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
			{#if labelFor}
				<Label for={labelFor}>{text}</Label>
			{:else}
				<span id="{id}-{field}-heading" class="text-sm leading-none font-medium">{text}</span>
			{/if}
			{#if error}
				<span id="{id}-{field}-error" class="text-destructive text-xs">({error})</span>
			{/if}
		</div>
		{@render hint(text, help)}
	</div>
{/snippet}

{#snippet targetField(
	field: 'identity' | 'ip',
	value: Target,
	choicesFor: NetworkObject[],
	placeholder: string,
	onChange: (value: Target) => void
)}
	<div class="flex min-w-0 gap-2">
		{#if 'objectId' in value}
			{@const object = known.get(value.objectId)}
			<div
				class="bg-muted/40 flex h-9 min-w-0 flex-1 items-center gap-2 rounded-md border px-3 text-sm"
				role="group"
				aria-labelledby="{id}-{field}-heading"
			>
				<span
					class="icon-[clarity--objects-solid] text-muted-foreground size-4 shrink-0"
					aria-hidden="true"
				></span>
				<span class="flex min-w-0 items-baseline gap-2">
					<span class="max-w-full shrink-0 truncate font-medium">
						{object?.name ?? `Object ${value.objectId}`}
					</span>
					<span class="text-muted-foreground truncate font-mono text-xs">
						{object?.entries?.[0]?.value}
					</span>
				</span>
			</div>
			{#if !locked}
				<Button
					type="button"
					variant="outline"
					size="icon"
					class="size-9 shrink-0"
					aria-label="Type a value instead"
					onclick={() => onChange({ value: '' })}
				>
					<span class="icon-[lucide--x] size-4" aria-hidden="true"></span>
				</Button>
			{/if}
		{:else}
			<Input
				id="{id}-{field}"
				value={value.value}
				{placeholder}
				class="min-w-0 flex-1 font-mono"
				disabled={locked || !range}
				autocomplete="off"
				spellcheck={false}
				oninput={(event) => onChange({ value: event.currentTarget.value })}
				onblur={() => (touched[field] = true)}
				aria-invalid={problem(field) ? true : undefined}
				aria-describedby={problem(field) ? `${id}-${field}-error` : undefined}
			/>
			{#if choicesFor.length && !locked}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger>
						{#snippet child({ props })}
							<Button {...props} type="button" variant="outline" class="h-9 shrink-0 gap-1.5">
								<span class="icon-[clarity--objects-solid] size-3.5" aria-hidden="true"></span>
								Use Object
							</Button>
						{/snippet}
					</DropdownMenu.Trigger>
					<DropdownMenu.Content align="end" class="max-w-80">
						{#each choicesFor as object (object.id)}
							<DropdownMenu.Item
								class="cursor-pointer"
								onSelect={() => {
									onChange({ objectId: object.id });
									touched[field] = true;
								}}
							>
								<span class="grid min-w-0">
									<span class="truncate">{object.name}</span>
									<span class="text-muted-foreground truncate font-mono text-xs">
										{object.entries?.[0]?.value}
									</span>
								</span>
							</DropdownMenu.Item>
						{/each}
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			{/if}
		{/if}
	</div>
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !saving) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-2xl"
		showCloseButton={false}
		escapeKeydownBehavior={saving ? 'ignore' : 'close'}
		interactOutsideBehavior={saving ? 'ignore' : 'close'}
		aria-busy={saving}
	>
		<form class="flex min-h-0 flex-1 flex-col" onsubmit={submit} novalidate>
			<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
				<Dialog.Header class="min-w-0 text-left">
					<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
						<span
							class="{readOnly
								? 'icon-[lucide--eye]'
								: saved
									? 'icon-[lucide--pencil]'
									: 'icon-[lucide--lock]'} text-zen-highlight-foreground size-5 shrink-0"
							aria-hidden="true"
						></span>
						<span class="min-w-0 break-all">
							{saved
								? readOnly
									? saved.hostname
									: `Edit Reservation — ${saved.hostname}`
								: 'New Reservation'}
						</span>
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						A fixed address this node always gives one client.
					</Dialog.Description>
				</Dialog.Header>
				<Dialog.Close disabled={saving}>
					{#snippet child({ props })}
						<Button
							{...props}
							variant="ghost"
							size="icon"
							class="size-9 shrink-0"
							disabled={saving}
						>
							<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
							<span class="sr-only">Close</span>
						</Button>
					{/snippet}
				</Dialog.Close>
			</div>
			<ScrollArea
				class="flex min-h-0 flex-1 flex-col"
				fade
				scrollbarYClasses="hidden"
				viewportProps={{
					class: 'min-h-0 flex-1 overscroll-contain',
					role: 'region',
					'aria-label': 'Reservation settings',
					tabindex: 0
				}}
			>
				<div class="space-y-5 p-4">
					<div class="grid gap-4 sm:grid-cols-2">
						<div class="min-w-0 space-y-2">
							{@render header(
								'range',
								'Range',
								'The range on the switch the client is on. It decides whether the client needs a MAC address (IPv4) or a DUID (IPv6).',
								`${id}-range`
							)}
							<Select.Root
								type="single"
								value={draft.rangeId === null ? '' : String(draft.rangeId)}
								onValueChange={setRange}
								disabled={locked}
							>
								<Select.Trigger
									id="{id}-range"
									class="bg-background dark:hover:bg-input/30 w-full"
									aria-invalid={problem('range') ? true : undefined}
									aria-describedby={problem('range') ? `${id}-range-error` : undefined}
								>
									{#if range}
										<span class="truncate">{rangeLabel(range)}</span>
									{:else}
										<span class="text-muted-foreground">Choose a Range</span>
									{/if}
								</Select.Trigger>
								<Select.Content>
									{#each ranges as candidate (candidate.id)}
										{@const slaac = rangeMode(candidate) === 'slaac'}
										<Select.Item
											value={String(candidate.id)}
											label={rangeLabel(candidate)}
											disabled={slaac}
										>
											<div class="grid min-w-0">
												<span class="truncate">{rangeLabel(candidate)}</span>
												<span
													class="text-muted-foreground truncate text-xs {slaac ? '' : 'font-mono'}"
												>
													{slaac
														? 'SLAAC only, so it hands out no addresses'
														: candidate.startIp
															? `${candidate.startIp} – ${candidate.endIp}`
															: 'Whole prefix'}
												</span>
											</div>
										</Select.Item>
									{:else}
										<p class="text-muted-foreground px-2 py-1.5 text-sm">There are no ranges.</p>
									{/each}
								</Select.Content>
							</Select.Root>
						</div>
						<div class="min-w-0 space-y-2">
							{@render header(
								'hostname',
								'Name',
								'The name this node gives the client in DNS. With a domain set in DHCP Settings it also answers as name.domain. Use letters, digits, - and _.',
								`${id}-hostname`
							)}
							<Input
								id="{id}-hostname"
								value={draft.hostname}
								placeholder="Printer"
								disabled={locked}
								autocomplete="off"
								spellcheck={false}
								oninput={(event) => (draft.hostname = event.currentTarget.value)}
								onblur={() => (touched.hostname = true)}
								aria-invalid={problem('hostname') ? true : undefined}
								aria-describedby={problem('hostname') ? `${id}-hostname-error` : undefined}
							/>
						</div>
					</div>
					<div class="min-w-0 space-y-2">
						{@render header(
							'identity',
							identityLabel,
							range?.type === 'ipv6'
								? 'The DHCPv6 client’s DUID, which identifies it across reboots. Copy it from the Leases list when the client already has a lease.'
								: 'The client’s network card address, like aa:bb:cc:dd:ee:ff.',
							'value' in draft.identity ? `${id}-identity` : undefined
						)}
						{@render targetField(
							'identity',
							draft.identity,
							range ? identityObjects(objects, range.type) : [],
							range?.type === 'ipv6'
								? '00:01:00:01:2A:BC:DE:F0'
								: range
									? 'AA:BB:CC:DD:EE:FF'
									: 'Choose a Range First',
							(value) => (draft.identity = value)
						)}
					</div>
					<div class="min-w-0 space-y-2">
						{@render header(
							'ip',
							'IP Address',
							ipHint,
							'value' in draft.ip ? `${id}-ip` : undefined
						)}
						{@render targetField(
							'ip',
							draft.ip,
							range ? ipObjects(objects, range.type) : [],
							range ? poolSuggestion(selectedSwitch, range.type)[0] : 'Choose a Range First',
							(value) => (draft.ip = value)
						)}
					</div>
					<div class="min-w-0 space-y-2">
						{@render header(
							'comments',
							'Comments',
							'Optional notes about the client.',
							`${id}-comments`
						)}
						<Textarea
							id="{id}-comments"
							value={draft.comments}
							placeholder="Optional"
							rows={2}
							class="min-h-16 resize-y"
							disabled={locked}
							oninput={(event) => (draft.comments = event.currentTarget.value)}
							onblur={() => (touched.comments = true)}
							aria-invalid={problem('comments') ? true : undefined}
							aria-describedby={problem('comments') ? `${id}-comments-error` : undefined}
						/>
					</div>
				</div>
			</ScrollArea>
			{#if saveError}
				<p class="text-destructive shrink-0 border-t px-4 py-3 text-sm break-words" role="alert">
					{saveError}
				</p>
			{/if}
			{#if readOnly}
				<p class="text-muted-foreground shrink-0 border-t p-4 text-sm">
					You can view this reservation but not change it.
				</p>
			{:else}
				<div class="flex shrink-0 items-center justify-between gap-3 border-t p-4">
					<Button
						type="button"
						variant="outline"
						class="h-9"
						disabled={saving || (Boolean(saved) && !changed)}
						onclick={reset}
					>
						Reset
					</Button>
					<Button
						type="submit"
						class="h-9 gap-2"
						disabled={saving || (Boolean(saved) && !changed) || (attempted && !valid)}
					>
						{#if saving}
							<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
							></span>
							{saved ? 'Saving…' : 'Reserving…'}
						{:else}
							{saved ? 'Save Changes' : 'Reserve Address'}
						{/if}
					</Button>
				</div>
			{/if}
		</form>
	</Dialog.Content>
</Dialog.Root>
