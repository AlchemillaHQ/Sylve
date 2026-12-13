<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { saveHostInterfaceL3 } from '$lib/api/network/ifaceL3';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { Iface } from '$lib/types/network/iface';
	import type {
		HostInterfaceL3Entry,
		HostInterfaceL3PendingEntry
	} from '$lib/types/network/ifaceL3';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { parseIPv4Prefix } from '$lib/utils/inet';
	import { onDestroy, untrack, type Snippet } from 'svelte';
	import {
		addressKey,
		addressOwners,
		fieldError,
		hostAddressProblem,
		interfaceAddresses,
		requestError,
		type Field
	} from './interfaces';
	import { typing } from '../../typing.svelte';

	type Mode = 'inherit' | 'enabled' | 'disabled';
	type Draft = { addresses: string[]; mtu: string; metric: string; ipv6Mode: Mode };

	let {
		hostname,
		iface,
		entry,
		interfaces,
		rows,
		readOnly = '',
		onClose,
		onPending,
		onLost
	}: {
		hostname: string;
		iface: Iface;
		entry: HostInterfaceL3Entry | null;
		interfaces: Iface[];
		rows: HostInterfaceL3Entry[];
		readOnly?: string;
		onClose: () => void;
		onPending: (entry: HostInterfaceL3PendingEntry) => void;
		onLost: (name: string) => void;
	} = $props();

	const MODES: { value: Mode; label: string; description: string }[] = [
		{ value: 'inherit', label: 'Leave As Found', description: 'Keep its current IPv6 settings' },
		{ value: 'enabled', label: 'On', description: 'Turn IPv6 on for this interface' },
		{ value: 'disabled', label: 'Off', description: 'Turn IPv6 off on this interface' }
	];

	const id = $props.id();
	const lifetime = new AbortController();
	const saved = untrack(() => entry);
	const live = untrack(() => iface);
	const name = live.name;
	const owners = untrack(() => addressOwners(interfaces, rows, name));
	const currentMTU = live.mtu ?? saved?.mtu ?? 1500;
	const managed = new Set(
		(saved?.managedAddresses ?? [])
			.filter((address) => address.family === 'inet')
			.map((address) => address.address.split('/')[0])
	);
	const foreignPrefixes = new Set(
		interfaceAddresses(live)
			.filter((address) => address.family === 'IPv4' && !managed.has(address.ip))
			.map((address) => parseIPv4Prefix(address.cidr)?.key)
			.filter((key) => key !== undefined)
	);
	const initial: Draft = {
		addresses:
			saved?.addresses.map((address) => `${address.address}/${address.prefixLength}`) ?? [],
		mtu: String(saved?.mtu ?? ''),
		metric: String(saved?.metric ?? ''),
		ipv6Mode: MODES.find((mode) => mode.value === saved?.ipv6Mode)?.value ?? 'inherit'
	};

	let draft = $state<Draft>(fresh(initial));
	let touched = $state<Record<string, boolean>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let serverErrors = $state<Partial<Record<Field, { message: string; value: string }>>>({});
	let locked = $derived(saving || Boolean(readOnly));
	let filled = $derived(draft.addresses.map((value) => value.trim()).filter(Boolean));
	let hasIPv6 = $derived(filled.some((value) => value.includes(':')));
	let changed = $derived(snapshot(draft) !== snapshot(initial));
	let rowProblems = $derived(draft.addresses.map((value, index) => addressProblem(value, index)));
	let groups = $derived(draft.addresses.map((value) => parseIPv4Prefix(value)?.key ?? null));
	let overlapping = $derived.by(() => {
		const prefixes = draft.addresses
			.map((value) => parseIPv4Prefix(value))
			.filter((prefix) => prefix !== null);
		return prefixes.some((left, index) =>
			prefixes
				.slice(index + 1)
				.some(
					(right) => left.key !== right.key && left.start <= right.end && right.start <= left.end
				)
		);
	});
	let problems = $derived<Record<Field, string>>({
		addresses: rowProblems.find(Boolean) ?? '',
		mtu: numberProblem(draft.mtu, 68, 65535) || mtuFloorProblem(),
		metric: numberProblem(draft.metric, 0, 255),
		ipv6Mode:
			draft.ipv6Mode === 'disabled' && hasIPv6
				? 'Remove the IPv6 addresses before turning IPv6 off'
				: ''
	});
	let valid = $derived(Object.values(problems).every((issue) => !issue));

	function fresh(value: Draft): Draft {
		return {
			...value,
			addresses: value.addresses.length ? [...value.addresses] : ['']
		};
	}

	function snapshot(value: Draft): string {
		return JSON.stringify([
			value.addresses.map((address) => address.trim()).filter(Boolean),
			value.mtu.trim(),
			value.metric.trim(),
			value.ipv6Mode
		]);
	}

	function current(field: Field): string {
		if (field === 'addresses') return JSON.stringify(filled);
		return draft[field].trim();
	}

	function numberProblem(value: string, min: number, max: number): string {
		const trimmed = value.trim();
		if (!trimmed) return '';
		const parsed = Number(trimmed);
		return /^\d+$/.test(trimmed) && parsed >= min && parsed <= max ? '' : `Use ${min} to ${max}`;
	}

	function mtuFloorProblem(): string {
		const mtu = Number(draft.mtu.trim());
		if (!draft.mtu.trim() || mtu >= 1280) return '';
		return hasIPv6 || draft.ipv6Mode === 'enabled' ? 'Use at least 1280 while IPv6 is on' : '';
	}

	function addressProblem(value: string, index: number): string {
		const issue = hostAddressProblem(value);
		const key = addressKey(value);
		if (issue || !key) return issue;
		if (draft.addresses.slice(0, index).some((other) => addressKey(other) === key)) {
			return 'It’s listed twice';
		}
		const owner = owners.get(key);
		return owner ? `It’s already on ${owner}` : '';
	}

	function problem(field: Field): string {
		const server = serverErrors[field];
		if (server && server.value === current(field)) return server.message;
		const issue = problems[field];
		if (typing(`${id}-${field === 'addresses' ? 'address' : field}`)) return '';
		if (!issue || attempted || field === 'ipv6Mode') return issue;
		if (field === 'addresses') {
			const index = rowProblems.findIndex(Boolean);
			return touched[`address-${index}`] ? issue : '';
		}
		return touched[field] && draft[field].trim() ? issue : '';
	}

	function rowInvalid(index: number): boolean {
		return Boolean(
			rowProblems[index] &&
			!typing(`${id}-address-${index}`) &&
			(attempted || touched[`address-${index}`])
		);
	}

	function primaryState(index: number): 'primary' | 'secondary' | 'alias' | '' {
		const key = groups[index];
		if (!key) return '';
		if (foreignPrefixes.has(key)) return 'alias';
		const members = groups.flatMap((other, position) => (other === key ? [position] : []));
		if (members.length < 2) return '';
		return members[0] === index ? 'primary' : 'secondary';
	}

	function makePrimary(index: number) {
		const first = groups.indexOf(groups[index]);
		const next = [...draft.addresses];
		const [moved] = next.splice(index, 1);
		next.splice(first, 0, moved);
		draft.addresses = next;
		touched = {};
	}

	function removeAddress(index: number) {
		draft.addresses =
			draft.addresses.length === 1 ? [''] : draft.addresses.filter((_, other) => other !== index);
		touched = {};
	}

	function reset() {
		draft = fresh(initial);
		touched = {};
		attempted = false;
		saveError = '';
		serverErrors = {};
	}

	onDestroy(() => lifetime.abort());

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
		try {
			const response = await saveHostInterfaceL3(
				name,
				{
					addresses: filled.map((address) => ({ address })),
					mtu: draft.mtu.trim() ? Number(draft.mtu) : null,
					metric: draft.metric.trim() ? Number(draft.metric) : null,
					ipv6Mode: hasIPv6 && draft.ipv6Mode === 'inherit' ? 'enabled' : draft.ipv6Mode,
					expectedRevision: saved?.revision ?? 0
				},
				{ hostname, signal: lifetime.signal }
			);
			if (lifetime.signal.aborted) return;
			if (!isAPIResponse(response)) {
				onPending(response);
				onClose();
				return;
			}
			if (response.message === 'Request failed') {
				saveError = `${hostname} stopped responding. If the new settings cut the connection, they’re undone within a minute.`;
				onLost(name);
				return;
			}
			const detail = fieldError(response);
			if (detail) {
				serverErrors[detail.field] = { message: detail.message, value: current(detail.field) };
			} else {
				saveError = requestError(response, 'The settings couldn’t be applied.');
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			saveError = 'The settings couldn’t be applied.';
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
			class="z-60 max-w-64 text-left leading-5"
		>
			{description}
		</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

{#snippet heading(field: Field, text: string, description: string, labelFor?: string)}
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
		{@render hint(text, description)}
	</div>
{/snippet}

{#snippet badge(text: string, description: string, icon: Snippet | null = null)}
	<Tooltip.Root delayDuration={300}>
		<Tooltip.Trigger
			type="button"
			class="bg-muted text-muted-foreground focus-visible:ring-ring inline-flex h-9 shrink-0 cursor-help items-center gap-1.5 rounded-md px-2.5 text-xs focus-visible:ring-2 focus-visible:outline-none"
		>
			{#if icon}{@render icon()}{/if}
			{text}
		</Tooltip.Trigger>
		<Tooltip.Content side="top" sideOffset={6} class="z-60 max-w-64 text-left">
			{description}
		</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

{#snippet crown()}
	<span class="icon-[lucide--crown] size-3.5" aria-hidden="true"></span>
{/snippet}

{#snippet addressesField()}
	<section class="min-w-0 space-y-2" aria-labelledby="{id}-addresses-heading">
		{@render heading(
			'addresses',
			'Addresses',
			'Static addresses in CIDR form. When several IPv4 addresses share a subnet, the first owns the route to it and the others are added as single-address aliases.'
		)}
		<ul class="space-y-2">
			{#each draft.addresses as value, index (index)}
				{@const role = primaryState(index)}
				<li class="flex min-w-0 items-center gap-2">
					<Input
						id="{id}-address-{index}"
						{value}
						placeholder={index === 0 ? '10.0.0.5/24' : '2001:db8::5/64'}
						disabled={locked}
						autocomplete="off"
						autocapitalize="off"
						spellcheck={false}
						class="min-w-0 flex-1 font-mono"
						aria-label="Address {index + 1}"
						aria-invalid={rowInvalid(index) || undefined}
						aria-describedby={rowInvalid(index) ? `${id}-addresses-error` : undefined}
						oninput={(event) => (draft.addresses[index] = event.currentTarget.value)}
						onblur={() => (touched[`address-${index}`] = true)}
					/>
					{#if role === 'primary'}
						{@render badge('Primary', 'It owns the route to this subnet.', crown)}
					{:else if role === 'alias'}
						{@render badge(
							'Alias',
							'An address Sylve doesn’t manage already owns this subnet, so this one is added as a single-address alias.'
						)}
					{:else if role === 'secondary' && !locked}
						<Button
							type="button"
							variant="outline"
							class="h-9 shrink-0 gap-1.5 px-2.5 text-xs"
							onclick={() => makePrimary(index)}
						>
							{@render crown()}Make Primary
						</Button>
					{/if}
					{#if !locked}
						<Button
							type="button"
							variant="outline"
							size="icon"
							class="size-9 shrink-0"
							aria-label="Remove address {index + 1}"
							onclick={() => removeAddress(index)}
						>
							<span class="icon-[lucide--x] size-4" aria-hidden="true"></span>
						</Button>
					{/if}
				</li>
			{/each}
		</ul>
		{#if overlapping}
			<p class="text-xs text-amber-600 dark:text-amber-400">
				Some of these subnets overlap. Check the routing before applying.
			</p>
		{/if}
		{#if !locked}
			<Button
				type="button"
				variant="outline"
				class="h-8 gap-1.5 px-2.5 text-xs"
				onclick={() => (draft.addresses = [...draft.addresses, ''])}
			>
				<span class="icon-[lucide--plus] size-3.5" aria-hidden="true"></span>Add Address
			</Button>
		{/if}
	</section>
{/snippet}

{#snippet numberField(
	field: 'mtu' | 'metric',
	text: string,
	placeholder: string,
	description: string
)}
	{@const error = problem(field)}
	<div class="min-w-0 space-y-2">
		{@render heading(field, text, description, `${id}-${field}`)}
		<Input
			id="{id}-{field}"
			value={draft[field]}
			{placeholder}
			inputmode="numeric"
			disabled={locked}
			autocomplete="off"
			class="font-mono"
			aria-invalid={error ? true : undefined}
			aria-describedby={error ? `${id}-${field}-error` : undefined}
			oninput={(event) => (draft[field] = event.currentTarget.value)}
			onblur={() => (touched[field] = true)}
		/>
	</div>
{/snippet}

{#snippet ipv6Field()}
	<section class="space-y-3" aria-labelledby="{id}-ipv6Mode-heading">
		{@render heading(
			'ipv6Mode',
			'IPv6',
			'Whether IPv6 is on for this interface. On gives it a link-local address but doesn’t configure addresses from router advertisements. Adding an IPv6 address while it’s left as found turns it on.'
		)}
		<RadioGroup.Root
			value={draft.ipv6Mode}
			onValueChange={(value) => (draft.ipv6Mode = value as Mode)}
			disabled={locked}
			class="grid gap-2 sm:grid-cols-3"
			aria-labelledby="{id}-ipv6Mode-heading"
			aria-describedby={problem('ipv6Mode') ? `${id}-ipv6Mode-error` : undefined}
		>
			{#each MODES as mode (mode.value)}
				<label
					for="{id}-mode-{mode.value}"
					class="has-[[data-state=checked]]:border-primary has-[[data-state=checked]]:bg-muted/40 flex min-w-0 cursor-pointer flex-col gap-1 rounded-lg border p-2.5 has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-70"
				>
					<span class="flex items-center justify-between gap-2">
						<span class="text-sm leading-tight font-medium">{mode.label}</span>
						<RadioGroup.Item value={mode.value} id="{id}-mode-{mode.value}" />
					</span>
					<span class="text-muted-foreground text-xs leading-snug">{mode.description}</span>
				</label>
			{/each}
		</RadioGroup.Root>
	</section>
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !saving) onClose();
	}}
>
	<Dialog.Content
		class="flex h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:h-[min(38rem,90dvh)] sm:max-w-2xl"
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
								: 'icon-[lucide--globe-lock]'} text-zen-highlight-foreground size-5 shrink-0"
							aria-hidden="true"
						></span>
						<span class="min-w-0 break-all">Host IP — {name}</span>
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						The addresses, MTU, metric and IPv6 setting Sylve manages for {name}.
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
				class="min-h-0 flex-1"
				fade
				scrollbarYClasses="hidden"
				viewportProps={{
					class: 'overscroll-contain',
					role: 'region',
					'aria-label': 'Host IP settings',
					tabindex: 0
				}}
			>
				<div class="space-y-5 p-4">
					{@render addressesField()}
					<div class="grid gap-4 sm:grid-cols-2">
						{@render numberField(
							'mtu',
							'MTU',
							String(currentMTU),
							saved
								? `Leave empty to go back to ${saved.mtuBaseline ?? currentMTU}, the MTU it had before Sylve managed it.`
								: 'Leave empty to keep the current MTU.'
						)}
						{@render numberField(
							'metric',
							'Metric',
							'Not Managed',
							saved
								? `Routes through this interface get this metric. Leave empty to go back to ${saved.metricBaseline ?? 0}.`
								: 'Routes through this interface get this metric. Leave empty to keep the current one.'
						)}
					</div>
					{@render ipv6Field()}
				</div>
			</ScrollArea>
			{#if saveError}
				<p class="text-destructive shrink-0 border-t px-4 py-3 text-sm break-words" role="alert">
					{saveError}
				</p>
			{/if}
			<div class="flex shrink-0 items-center justify-between gap-3 border-t p-4">
				{#if readOnly}
					<p class="text-muted-foreground text-sm">{readOnly}</p>
					<Dialog.Close>
						{#snippet child({ props })}
							<Button {...props} variant="outline" class="h-9">Close</Button>
						{/snippet}
					</Dialog.Close>
				{:else}
					<Button
						type="button"
						variant="outline"
						class="h-9"
						disabled={saving || !changed}
						onclick={reset}
					>
						Reset
					</Button>
					<Button
						type="submit"
						class="h-9 gap-2"
						disabled={saving || !changed || (attempted && !valid)}
					>
						{#if saving}
							<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
							></span>
							Applying…
						{:else}
							Apply Settings
						{/if}
					</Button>
				{/if}
			</div>
		</form>
	</Dialog.Content>
</Dialog.Root>
