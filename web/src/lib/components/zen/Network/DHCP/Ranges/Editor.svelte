<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createDHCPRange, updateDHCPRange } from '$lib/api/network/dhcp';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { DHCPRange } from '$lib/types/network/dhcp';
	import { isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../../Shares/shared';
	import {
		FAMILY_LABEL,
		MODES,
		poolSuggestion,
		rangeDraft,
		rangeFieldError,
		rangeProblems,
		rangeRequest,
		rangeSwitchKey,
		requestError,
		subnetLabel,
		switchSubnets,
		UNIT_LABEL,
		type DHCPSwitch,
		type Family,
		type Mode,
		type RangeDraft,
		type RangeField,
		type Unit
	} from '../dhcp';
	import { typing } from '../../../typing.svelte';

	let {
		hostname,
		range,
		switches,
		enabled,
		ranges,
		readOnly = false,
		onClose,
		onSaved
	}: {
		hostname: string;
		range?: DHCPRange;
		switches: DHCPSwitch[];
		enabled: Set<string>;
		ranges: DHCPRange[];
		readOnly?: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const lifetime = new AbortController();
	const saved = untrack(() => range);
	const initial = rangeDraft(saved);
	const units: Unit[] =
		initial.unit === 's' ? ['s', 'm', 'h', 'd', 'never'] : ['m', 'h', 'd', 'never'];

	let draft = $state<RangeDraft>(structuredClone(initial));
	let touched = $state<Partial<Record<'switch' | 'start' | 'end' | 'leaseTime', boolean>>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let serverErrors = $state<Partial<Record<RangeField, { message: string; value: string }>>>({});
	let locked = $derived(saving || readOnly);
	let selected = $derived(switches.find((sw) => sw.key === draft.switchKey));
	let issues = $derived.by(() => {
		const problems = rangeProblems(draft, selected);
		if (draft.switchKey && !selected && switches.length) problems.switch = 'It no longer exists';
		else if (selected && blockedReason(selected)) problems.switch = blockedReason(selected);
		return problems;
	});
	let valid = $derived(Object.values(issues).every((issue) => !issue));
	let changed = $derived(
		!saved || JSON.stringify(rangeRequest(draft)) !== JSON.stringify(rangeRequest(initial))
	);
	let poolShown = $derived(draft.family === 'ipv4' || draft.mode !== 'slaac');
	let router = $derived(draft.router ?? !selected?.slaac);
	let suggestion = $derived(poolSuggestion(selected, draft.family));
	let subnetText = $derived(switchSubnets(selected, draft.family).map(subnetLabel).join(', '));
	let switchName = $derived(
		selected?.name ?? saved?.standardSwitch?.name ?? saved?.manualSwitch?.name ?? 'Missing Switch'
	);

	onDestroy(() => lifetime.abort());

	function blockedReason(sw: DHCPSwitch): string {
		if (sw.layer2) return 'It’s layer 2 only';
		if (!enabled.has(sw.key)) return 'Turn it on in DHCP Settings first';
		const taken = ranges.some(
			(other) =>
				other.id !== saved?.id && other.type === draft.family && rangeSwitchKey(other) === sw.key
		);
		return taken ? `It already has an ${FAMILY_LABEL[draft.family]} range` : '';
	}

	function fieldValue(field: RangeField): string {
		const values: Record<RangeField, unknown> = {
			switch: [draft.switchKey, draft.family],
			pool: [draft.switchKey, draft.family, draft.mode, draft.start.trim(), draft.end.trim()],
			leaseTime: [draft.amount.trim(), draft.unit]
		};
		return JSON.stringify(values[field]);
	}

	function problem(field: RangeField): string {
		const server = serverErrors[field];
		if (server && server.value === fieldValue(field)) return server.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		const seen =
			field === 'pool'
				? touched.end || (touched.start && !draft.end.trim())
				: touched[field as 'switch' | 'leaseTime'];
		return seen && issue !== 'Required' ? issue : '';
	}

	function setFamily(family: Family) {
		if (draft.family === family) return;
		draft.family = family;
		draft.mode = 'dhcp';
		draft.start = '';
		draft.end = '';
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
		const payload = rangeRequest(draft);
		const label = `${FAMILY_LABEL[draft.family]} range on ${switchName}`;
		const fallback = saved ? 'The range couldn’t be saved.' : 'The range couldn’t be added.';
		try {
			const options = { hostname, signal: lifetime.signal };
			const response = saved
				? await updateDHCPRange(saved.id, payload, options)
				: await createDHCPRange(payload, options);
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(saved ? `${label} saved` : `${label} added`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			if (errorCode(response) === 'dhcp_range_not_found') {
				toast.error('The range no longer exists.', { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			const detail = rangeFieldError(response);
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

{#snippet header(
	field: RangeField | 'family' | 'mode',
	text: string,
	help: string,
	labelFor?: string
)}
	{@const error = field === 'family' || field === 'mode' ? '' : problem(field)}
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

{#snippet cards(
	key: string,
	value: string,
	options: { value: string; label: string; description: string }[],
	disabled: boolean,
	onChange: (value: string) => void
)}
	<RadioGroup.Root
		{value}
		onValueChange={onChange}
		{disabled}
		class="grid gap-2 {options.length === 3 ? 'sm:grid-cols-3' : 'sm:grid-cols-2'}"
		aria-labelledby="{id}-{key}-heading"
	>
		{#each options as option (option.value)}
			<label
				for="{id}-{key}-{option.value}"
				class="has-[[data-state=checked]]:border-primary has-[[data-state=checked]]:bg-muted/40 flex min-w-0 cursor-pointer flex-col gap-1 rounded-lg border p-2.5 has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-70"
			>
				<span class="flex items-center justify-between gap-2">
					<span class="text-sm leading-tight font-medium">{option.label}</span>
					<RadioGroup.Item value={option.value} id="{id}-{key}-{option.value}" />
				</span>
				<span class="text-muted-foreground truncate text-xs leading-snug" title={option.description}
					>{option.description}</span
				>
			</label>
		{/each}
	</RadioGroup.Root>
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
									: 'icon-[lucide--plus]'} text-zen-highlight-foreground size-5 shrink-0"
							aria-hidden="true"
						></span>
						<span class="min-w-0 break-all">
							{saved
								? `${readOnly ? '' : 'Edit '}${FAMILY_LABEL[saved.type]} Range — ${switchName}`
								: 'New Range'}
						</span>
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						The addresses this node hands out on a switch.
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
					'aria-label': 'Range settings',
					tabindex: 0
				}}
			>
				<div class="space-y-5 p-4">
					<div class="min-w-0 space-y-2">
						{@render header(
							'switch',
							'Switch',
							'The switch whose clients get addresses from this range. Turn DHCP on for a switch in DHCP Settings to see it here.',
							`${id}-switch`
						)}
						<Select.Root
							type="single"
							value={draft.switchKey}
							onValueChange={(value) => {
								draft.switchKey = value;
								touched.switch = true;
							}}
							disabled={locked}
						>
							<Select.Trigger
								id="{id}-switch"
								class="bg-background dark:hover:bg-input/30 w-full"
								aria-invalid={problem('switch') ? true : undefined}
								aria-describedby={problem('switch') ? `${id}-switch-error` : undefined}
							>
								{#if draft.switchKey}
									<span class="flex min-w-0 items-baseline gap-2">
										<span class="truncate">{switchName}</span>
										{#if selected?.iface}
											<span class="text-muted-foreground truncate font-mono text-xs"
												>{selected.iface}</span
											>
										{/if}
									</span>
								{:else}
									<span class="text-muted-foreground">Choose a Switch</span>
								{/if}
							</Select.Trigger>
							<Select.Content>
								{#each switches as choice (choice.key)}
									{@const blocked = blockedReason(choice)}
									<Select.Item value={choice.key} label={choice.name} disabled={Boolean(blocked)}>
										<div class="grid min-w-0">
											<span class="flex min-w-0 items-baseline gap-2">
												<span class="truncate">{choice.name}</span>
												<span class="text-muted-foreground truncate font-mono text-xs"
													>{choice.iface}</span
												>
											</span>
											<span class="text-muted-foreground truncate text-xs">
												{blocked ||
													switchSubnets(choice, draft.family)
														.map((subnet) => subnet.cidr)
														.join(', ') ||
													`No ${FAMILY_LABEL[draft.family]} address`}
											</span>
										</div>
									</Select.Item>
								{:else}
									<p class="text-muted-foreground px-2 py-1.5 text-sm">There are no switches.</p>
								{/each}
							</Select.Content>
						</Select.Root>
					</div>
					<section class="space-y-3">
						{@render header(
							'family',
							'Family',
							saved
								? 'A range hands out IPv4 or IPv6 addresses. It can’t change once the range exists.'
								: 'A range hands out IPv4 or IPv6 addresses. A switch can have one of each.'
						)}
						{@render cards(
							'family',
							draft.family,
							[
								{ value: 'ipv4', label: 'IPv4', description: 'Classic DHCP' },
								{ value: 'ipv6', label: 'IPv6', description: 'DHCPv6 and router advertisements' }
							],
							locked || Boolean(saved),
							(value) => setFamily(value as Family)
						)}
					</section>
					{#if draft.family === 'ipv6'}
						<section class="space-y-3">
							{@render header(
								'mode',
								'Mode',
								'This node sends router advertisements on the switch. With DHCPv6 they tell clients to ask for a pool address. DHCPv6 + SLAAC also lets clients make one of their own. SLAAC Only advertises without a pool.'
							)}
							{@render cards('mode', draft.mode, MODES, locked, (value) => {
								draft.mode = value as Mode;
							})}
							<div
								class="flex min-h-9 items-center justify-between gap-3 rounded-md border px-3 py-2"
							>
								<div class="flex min-w-0 items-center gap-2.5">
									<Checkbox
										id="{id}-router"
										checked={router}
										disabled={locked}
										onCheckedChange={(value) => (draft.router = value === true)}
									/>
									<Label for="{id}-router" class="leading-snug">Advertise as Default Router</Label>
								</div>
								{@render hint(
									'Advertise as Default Router',
									'The router advertisements also offer this node as the switch’s default IPv6 router. Turn it off when another router serves the switch or this node can’t route its IPv6 traffic; clients still learn to use DHCPv6 or SLAAC. It starts off on a switch that gets its own IPv6 address by SLAAC.'
								)}
							</div>
						</section>
					{/if}
					{#if poolShown}
						<div class="min-w-0 space-y-2">
							{@render header(
								'pool',
								'Address Pool',
								`The first and last address handed out. They must sit in the switch’s subnet and leave out this node’s own address.${subnetText ? ` The subnet is ${subnetText}.` : ''}`,
								`${id}-pool-start`
							)}
							<div class="flex min-w-0 items-center gap-2">
								<Input
									id="{id}-pool-start"
									value={draft.start}
									placeholder={suggestion[0]}
									class="min-w-0 flex-1 font-mono"
									disabled={locked}
									autocomplete="off"
									spellcheck={false}
									aria-label="First address"
									oninput={(event) => (draft.start = event.currentTarget.value)}
									onblur={() => (touched.start = true)}
									aria-invalid={problem('pool') ? true : undefined}
									aria-describedby={problem('pool') ? `${id}-pool-error` : undefined}
								/>
								<span class="text-muted-foreground shrink-0" aria-hidden="true">–</span>
								<Input
									id="{id}-pool-end"
									value={draft.end}
									placeholder={suggestion[1]}
									class="min-w-0 flex-1 font-mono"
									disabled={locked}
									autocomplete="off"
									spellcheck={false}
									aria-label="Last address"
									oninput={(event) => (draft.end = event.currentTarget.value)}
									onblur={() => (touched.end = true)}
									aria-invalid={problem('pool') ? true : undefined}
									aria-describedby={problem('pool') ? `${id}-pool-error` : undefined}
								/>
							</div>
						</div>
					{/if}
					<div class="min-w-0 space-y-2">
						{@render header(
							'leaseTime',
							'Lease Time',
							'How long a client keeps an address before it must renew. dnsmasq needs at least 2 minutes.',
							draft.unit === 'never' ? `${id}-leaseTime-unit` : `${id}-leaseTime-amount`
						)}
						<div class="flex min-w-0 gap-2">
							{#if draft.unit !== 'never'}
								<Input
									id="{id}-leaseTime-amount"
									value={draft.amount}
									placeholder="Amount"
									inputmode="numeric"
									class="min-w-0 flex-1"
									disabled={locked}
									autocomplete="off"
									oninput={(event) => (draft.amount = event.currentTarget.value)}
									onblur={() => (touched.leaseTime = true)}
									aria-invalid={problem('leaseTime') ? true : undefined}
									aria-describedby={problem('leaseTime') ? `${id}-leaseTime-error` : undefined}
								/>
							{/if}
							<Select.Root
								type="single"
								value={draft.unit}
								onValueChange={(value) => {
									draft.unit = value as Unit;
									if (value !== 'never' && !draft.amount.trim()) draft.amount = '12';
									touched.leaseTime = true;
								}}
								disabled={locked}
							>
								<Select.Trigger
									id="{id}-leaseTime-unit"
									class="bg-background dark:hover:bg-input/30 {draft.unit === 'never'
										? 'w-full'
										: 'w-40 shrink-0'}"
									aria-label={draft.unit === 'never' ? undefined : 'Unit'}
								>
									{UNIT_LABEL[draft.unit]}
								</Select.Trigger>
								<Select.Content>
									{#each units as unit (unit)}
										<Select.Item value={unit} label={UNIT_LABEL[unit]} />
									{/each}
								</Select.Content>
							</Select.Root>
						</div>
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
					You can view this range but not change it.
				</p>
			{:else}
				<div class="flex shrink-0 items-center justify-between gap-3 border-t p-4">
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
						disabled={saving || (Boolean(saved) && !changed) || (attempted && !valid)}
					>
						{#if saving}
							<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
							></span>
							{saved ? 'Saving…' : 'Adding…'}
						{:else}
							{saved ? 'Save Changes' : 'Add Range'}
						{/if}
					</Button>
				</div>
			{/if}
		</form>
	</Dialog.Content>
</Dialog.Root>
