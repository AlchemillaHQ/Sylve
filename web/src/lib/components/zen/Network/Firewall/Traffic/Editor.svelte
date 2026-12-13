<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createFirewallTrafficRule, updateFirewallTrafficRule } from '$lib/api/network/firewall';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { Iface } from '$lib/types/network/iface';
	import type { NetworkObject } from '$lib/types/network/object';
	import type { SwitchList } from '$lib/types/network/switch';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, tick, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../../Shares/shared';
	import {
		addressObjects,
		effectiveFamily,
		FAMILIES,
		familyLabel,
		firewallInterfaceChoices,
		isICMP,
		objectSummary,
		summaryText,
		portObjects,
		positionAfter,
		positionIndex,
		positionPriority,
		PROTOCOLS,
		protocolLabel,
		usesPorts,
		validationDetail,
		type Position,
		type Protocol
	} from '../rules';
	import {
		draftFrom,
		fieldError,
		icmpChoices,
		lockout,
		problems,
		request,
		requestError,
		uiConnection,
		type Draft,
		type Field,
		type Rule
	} from './traffic';
	import { typing } from '../../../typing.svelte';

	let {
		hostname,
		rule,
		copy,
		rows,
		interfaces,
		switches,
		objects,
		readOnly = false,
		onClose,
		onSaved
	}: {
		hostname: string;
		rule?: Rule;
		copy?: Rule;
		rows: Rule[];
		interfaces: Iface[];
		switches: SwitchList | null;
		objects: NetworkObject[];
		readOnly?: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const lifetime = new AbortController();
	const saved = untrack(() => rule);
	const original = untrack(() => copy);
	const managed = saved?.visible === false;
	const viewOnly = untrack(() => readOnly) || managed;
	const initial: Draft = original
		? { ...draftFrom(original), name: `${original.name} (Copy)` }
		: draftFrom(saved);
	const initialPosition: Position = original
		? positionAfter(
				original,
				untrack(() => rows)
			)
		: 'end';

	let draft = $state<Draft>(structuredClone(initial));
	let position = $state<Position>(initialPosition);
	let touched = $state<Partial<Record<Field, boolean>>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let detail = $state('');
	let serverErrors = $state<Partial<Record<Field, { message: string; value: string }>>>({});
	let locked = $derived(saving || viewOnly);
	let known = $derived(new Map(objects.map((object) => [object.id, object])));
	let issues = $derived(problems(draft));
	let valid = $derived(Object.values(issues).every((issue) => !issue));
	let changed = $derived(
		!saved || JSON.stringify(request(draft)) !== JSON.stringify(request(initial))
	);
	const choices = firewallInterfaceChoices(
		untrack(() => interfaces),
		untrack(() => switches),
		initial.interfaces
	);
	const choiceByValue = new Map(choices.map((choice) => [choice.value, choice]));
	let visibleRows = $derived(rows.filter((entry) => entry.visible));
	let positions = $derived([
		{ value: 'end', label: 'At the End', detail: '' },
		...visibleRows.map((entry, index) => ({
			value: `before-${entry.id}`,
			label: index === 0 ? 'At the Top' : `Before ${entry.name}`,
			detail: `#${rows.indexOf(entry) + 1}`
		}))
	]);
	let place = $derived<Position>(
		positions.some((option) => option.value === position) ? position : 'end'
	);
	let icmpOptions = $derived(icmpChoices(draft.protocol));
	let connection = $derived(uiConnection(interfaces));
	let current = $derived(rows.map((entry) => draftFrom(entry)));
	let warning = $derived.by(() => {
		if (viewOnly || draft.kind !== 'standard') return null;
		if (saved) {
			const index = rows.findIndex((entry) => entry.id === saved.id);
			if (index < 0) return null;
			const after = current.map((entry, at) => (at === index ? draft : entry));
			return lockout(current, index, after, index, connection, known);
		}
		const index = positionIndex(place, rows);
		const after = [...current.slice(0, index), draft, ...current.slice(index)];
		return lockout(current, -1, after, index, connection, known);
	});
	let connectionLabel = $derived(
		connection
			? `${connection.family === 'inet6' ? `[${connection.ip}]` : connection.ip}:${connection.port} on ${choiceByValue.get(connection.iface)?.label ?? connection.iface}`
			: ''
	);

	onDestroy(() => lifetime.abort());

	function fieldValue(field: Field): string {
		const values: Record<Field, unknown> = {
			name: draft.name.trim(),
			description: draft.description.trim(),
			rawPF: draft.rawPF.trim(),
			interfaces: [draft.direction, draft.interfaces],
			family: [draft.protocol, draft.family, draft.source, draft.destination],
			icmpTypes: [draft.protocol, draft.icmpTypes],
			source: [draft.source, draft.family, draft.protocol],
			sourcePorts: draft.sourcePorts,
			destination: [draft.destination, draft.source, draft.family, draft.protocol],
			destinationPorts: draft.destinationPorts
		};
		return JSON.stringify(values[field]);
	}

	function problem(field: Field): string {
		const server = serverErrors[field];
		if (server && server.value === fieldValue(field)) return server.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched[field] && issue !== 'Required' ? issue : '';
	}

	function shown(field: Field): boolean {
		if (draft.kind === 'advanced') return ['name', 'description', 'rawPF'].includes(field);
		if (field === 'rawPF') return false;
		if (field === 'icmpTypes') return isICMP(draft.protocol);
		if (field === 'sourcePorts' || field === 'destinationPorts') return usesPorts(draft.protocol);
		return true;
	}

	function reset() {
		draft = structuredClone(initial);
		position = initialPosition;
		touched = {};
		attempted = false;
		saveError = '';
		detail = '';
		serverErrors = {};
	}

	function setProtocol(protocol: Protocol) {
		draft.protocol = protocol;
		if (isICMP(protocol)) {
			const allowed = new Set(icmpChoices(protocol).map((option) => option.value));
			draft.icmpTypes = draft.icmpTypes.filter((type) => allowed.has(type));
		}
	}

	function setState(value: string) {
		draft.state = value === 'none' ? 'none' : initial.state === 'none' ? 'default' : initial.state;
	}

	function setResponse(value: string) {
		draft.response =
			value === 'return' ? 'return' : initial.response === 'return' ? 'default' : initial.response;
	}

	function submit(event: SubmitEvent) {
		event.preventDefault();
		if (viewOnly) return;
		attempted = true;
		if (saving || !valid || !changed) return;
		void save();
	}

	async function save() {
		saving = true;
		saveError = '';
		detail = '';
		const payload = request(draft, saved ? undefined : positionPriority(place, rows));
		const fallback = saved ? 'The rule couldn’t be saved.' : 'The rule couldn’t be added.';
		try {
			const options = { hostname, signal: lifetime.signal };
			const response = saved
				? await updateFirewallTrafficRule(saved.id, payload, options)
				: await createFirewallTrafficRule(payload, options);
			if (lifetime.signal.aborted) return;
			if (!isAPIResponse(response) || response.status === 'success') {
				toast.success(saved ? `${payload.name} saved` : `${payload.name} added`, {
					position: 'bottom-center'
				});
				onSaved();
				onClose();
				return;
			}
			if (errorCode(response) === 'firewall_traffic_rule_not_found') {
				toast.error(`${payload.name} no longer exists.`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			const found = fieldError(response, draft, (name) =>
				Boolean(choiceByValue.get(name)?.blocked)
			);
			if (found && shown(found.field)) {
				serverErrors[found.field] = { message: found.message, value: fieldValue(found.field) };
			} else {
				saveError = requestError(response, fallback);
				detail = validationDetail(response);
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

{#snippet header(field: Field | null, text: string, help: string, labelFor?: string)}
	{@const error = field ? problem(field) : ''}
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
	name: string,
	value: string,
	options: { value: string; label: string; description: string }[],
	onChange: (value: string) => void
)}
	<RadioGroup.Root
		{value}
		onValueChange={onChange}
		disabled={locked}
		class="grid gap-2 sm:grid-cols-2"
		aria-label={name}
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

{#snippet select(
	key: string,
	label: string,
	value: string,
	options: { value: string; label: string; detail?: string }[],
	onChange: (value: string) => void,
	disabled = false
)}
	{@const selected = options.find((option) => option.value === value)}
	{@const error = key === 'family' ? problem(key) : ''}
	<Select.Root type="single" {value} onValueChange={onChange} disabled={locked || disabled}>
		<Select.Trigger
			id="{id}-{key}"
			class="bg-background dark:hover:bg-input/30 w-full"
			aria-label={label}
			aria-invalid={error ? true : undefined}
			aria-describedby={error ? `${id}-${key}-error` : undefined}
		>
			<span class="truncate">{selected?.label ?? value}</span>
		</Select.Trigger>
		<Select.Content class="max-h-72">
			{#each options as option (option.value)}
				<Select.Item value={option.value} label={option.label}>
					<span class="flex min-w-0 items-baseline gap-2">
						<span class="truncate">{option.label}</span>
						{#if option.detail}
							<span class="text-muted-foreground shrink-0 font-mono text-xs">{option.detail}</span>
						{/if}
					</span>
				</Select.Item>
			{/each}
		</Select.Content>
	</Select.Root>
{/snippet}

{#snippet summary(object: NetworkObject | undefined)}
	{@const parts = objectSummary(object)}
	<span class="text-muted-foreground truncate text-xs" title={summaryText(parts) || undefined}>
		{#if parts.value}<span class="font-mono">{parts.value}</span
			>{/if}{#if parts.value && parts.note}
			·
		{/if}{parts.note}
	</span>
{/snippet}

{#snippet selector(
	field: 'source' | 'destination' | 'sourcePorts' | 'destinationPorts',
	title: string,
	help: string,
	choicesFor: NetworkObject[]
)}
	{@const value = draft[field]}
	<div class="min-w-0 space-y-2">
		{@render header(field, title, help, 'value' in value ? `${id}-${field}` : undefined)}
		<div class="flex min-w-0 gap-2">
			{#if 'objectId' in value}
				{@const object = known.get(value.objectId)}
				<div
					class="bg-muted/40 flex h-9 min-w-0 flex-1 items-center gap-2 rounded-md border px-3 text-sm"
					role="group"
					aria-labelledby="{id}-{field}-heading"
					aria-describedby={problem(field) ? `${id}-${field}-error` : undefined}
				>
					<span
						class="icon-[clarity--objects-solid] text-muted-foreground size-4 shrink-0"
						aria-hidden="true"
					></span>
					<span class="flex min-w-0 items-baseline gap-2">
						<span class="max-w-full shrink-0 truncate font-medium">
							{object?.name ?? `Object ${value.objectId}`}
						</span>
						{@render summary(object)}
					</span>
				</div>
				{#if !locked}
					<Button
						type="button"
						variant="outline"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Type a value instead"
						onclick={async () => {
							draft[field] = { value: '' };
							await tick();
							document.getElementById(`${id}-${field}`)?.focus();
						}}
					>
						<span class="icon-[lucide--x] size-4" aria-hidden="true"></span>
					</Button>
				{/if}
			{:else}
				<Input
					id="{id}-{field}"
					value={value.value}
					placeholder="Any"
					class="min-w-0 flex-1 font-mono"
					disabled={locked}
					autocomplete="off"
					spellcheck={false}
					oninput={(event) => (draft[field] = { value: event.currentTarget.value })}
					onblur={() => (touched[field] = true)}
					aria-invalid={problem(field) ? true : undefined}
					aria-describedby={problem(field) ? `${id}-${field}-error` : undefined}
				/>
				{#if choicesFor.length && !locked}
					<DropdownMenu.Root>
						<Tooltip.Root delayDuration={500}>
							<Tooltip.Trigger>
								{#snippet child({ props: tooltipProps })}
									<DropdownMenu.Trigger {...tooltipProps}>
										{#snippet child({ props })}
											<Button
												{...props}
												type="button"
												variant="outline"
												size="icon"
												class="size-9 shrink-0"
												aria-label="Use an object"
											>
												<span class="icon-[clarity--objects-solid] size-4" aria-hidden="true"
												></span>
											</Button>
										{/snippet}
									</DropdownMenu.Trigger>
								{/snippet}
							</Tooltip.Trigger>
							<Tooltip.Content side="top" sideOffset={6}>Use an Object</Tooltip.Content>
						</Tooltip.Root>
						<DropdownMenu.Content align="end" class="max-h-72 max-w-80 overflow-y-auto">
							{#each choicesFor as object (object.id)}
								<DropdownMenu.Item
									class="cursor-pointer"
									onSelect={() => {
										draft[field] = { objectId: object.id };
										touched[field] = true;
									}}
								>
									<span class="grid min-w-0">
										<span class="truncate">{object.name}</span>
										{@render summary(object)}
									</span>
								</DropdownMenu.Item>
							{/each}
						</DropdownMenu.Content>
					</DropdownMenu.Root>
				{/if}
			{/if}
		</div>
	</div>
{/snippet}

{#snippet toggle(key: 'quick' | 'log' | 'enabled', label: string, help: string)}
	<div class="flex min-h-9 items-center justify-between gap-3 rounded-md border px-3 py-2">
		<div class="flex min-w-0 items-center gap-2.5">
			<Checkbox
				id="{id}-{key}"
				checked={draft[key]}
				disabled={locked}
				onCheckedChange={(value) => (draft[key] = value === true)}
			/>
			<Label for="{id}-{key}" class="leading-snug">{label}</Label>
		</div>
		{@render hint(label, help)}
	</div>
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !saving) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-3xl"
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
							class="{managed
								? 'icon-[lucide--lock]'
								: viewOnly
									? 'icon-[lucide--eye]'
									: saved
										? 'icon-[lucide--pencil]'
										: 'icon-[lucide--plus]'} text-zen-highlight-foreground size-5 shrink-0"
							aria-hidden="true"
						></span>
						<span class="min-w-0 break-all">
							{saved ? (viewOnly ? saved.name : `Edit Rule — ${saved.name}`) : 'New Traffic Rule'}
						</span>
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						{saved
							? `The firewall traffic rule ${saved.name}.`
							: 'Let traffic through or block it by interface, protocol, address and port.'}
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
					'aria-label': 'Rule settings',
					tabindex: 0
				}}
			>
				<div class="space-y-5 p-4">
					{#if !saved}
						{@render cards(
							'kind',
							'Rule type',
							draft.kind,
							[
								{
									value: 'standard',
									label: 'Standard',
									description: 'Match by interface, address and port'
								},
								{ value: 'advanced', label: 'Advanced PF', description: 'Write PF rules by hand' }
							],
							(value) => (draft.kind = value as Draft['kind'])
						)}
					{/if}
					<div class="grid gap-4 {saved ? 'sm:grid-cols-2' : 'sm:grid-cols-3'}">
						<div class="min-w-0 space-y-2">
							{@render header('name', 'Name', 'How the rule is shown in Sylve.', `${id}-name`)}
							<Input
								id="{id}-name"
								value={draft.name}
								placeholder="Allow Web Traffic"
								disabled={locked}
								autocomplete="off"
								oninput={(event) => (draft.name = event.currentTarget.value)}
								onblur={() => (touched.name = true)}
								aria-invalid={problem('name') ? true : undefined}
								aria-describedby={problem('name') ? `${id}-name-error` : undefined}
							/>
						</div>
						<div class="min-w-0 space-y-2">
							{@render header(
								'description',
								'Description',
								'Optional notes about what the rule is for.',
								`${id}-description`
							)}
							<Input
								id="{id}-description"
								value={draft.description}
								placeholder="Optional"
								disabled={locked}
								autocomplete="off"
								oninput={(event) => (draft.description = event.currentTarget.value)}
								onblur={() => (touched.description = true)}
								aria-invalid={problem('description') ? true : undefined}
								aria-describedby={problem('description') ? `${id}-description-error` : undefined}
							/>
						</div>
						{#if !saved}
							<div class="min-w-0 space-y-2">
								{@render header(
									null,
									'Position',
									'Where the rule goes in the list. PF checks the rules from top to bottom: the last one that matches decides, unless a matching rule is Quick.',
									`${id}-position`
								)}
								{@render select(
									'position',
									'Position',
									place,
									positions,
									(value) => (position = value as Position)
								)}
							</div>
						{/if}
					</div>
					{#if draft.kind === 'advanced'}
						<div class="min-w-0 space-y-2">
							{@render header(
								'rawPF',
								'PF Rules',
								'PF filter rules, one per line: pass, block, match or antispoof. They run at this rule’s place in the list. NAT and redirects belong in NAT Rules.',
								`${id}-rawPF`
							)}
							<Textarea
								id="{id}-rawPF"
								value={draft.rawPF}
								placeholder="block in quick proto tcp to port 23"
								class="min-h-51 font-mono text-sm"
								disabled={locked}
								spellcheck={false}
								autocomplete="off"
								oninput={(event) => (draft.rawPF = event.currentTarget.value)}
								onblur={() => (touched.rawPF = true)}
								aria-invalid={problem('rawPF') ? true : undefined}
								aria-describedby={problem('rawPF') ? `${id}-rawPF-error` : undefined}
							/>
						</div>
					{:else}
						<div class="grid gap-4 sm:grid-cols-3">
							<div class="min-w-0 space-y-2">
								{@render header(
									null,
									'Action',
									'Pass lets matching traffic through and Block stops it, if this rule is the one that decides.',
									`${id}-action`
								)}
								{@render select(
									'action',
									'Action',
									draft.action,
									[
										{ value: 'pass', label: 'Pass' },
										{ value: 'block', label: 'Block' }
									],
									(value) => (draft.action = value as Draft['action'])
								)}
							</div>
							<div class="min-w-0 space-y-2">
								{@render header(
									null,
									'Direction',
									'Inbound rules check traffic as it arrives on an interface. Outbound rules check it as it leaves.',
									`${id}-direction`
								)}
								{@render select(
									'direction',
									'Direction',
									draft.direction,
									[
										{ value: 'in', label: 'Inbound' },
										{ value: 'out', label: 'Outbound' }
									],
									(value) => (draft.direction = value as Draft['direction'])
								)}
							</div>
							{#if draft.action === 'pass'}
								<div class="min-w-0 space-y-2">
									{@render header(
										null,
										'State',
										'Keep State remembers each connection, so its replies are let through without a rule of their own. No State checks every packet on its own.',
										`${id}-state`
									)}
									{@render select(
										'state',
										'State',
										draft.state === 'none' ? 'none' : 'keep',
										[
											{ value: 'keep', label: 'Keep State' },
											{ value: 'none', label: 'No State' }
										],
										setState
									)}
								</div>
							{:else}
								<div class="min-w-0 space-y-2">
									{@render header(
										null,
										'Response',
										'Drop discards blocked packets without a word. Return answers with a TCP reset or an ICMP unreachable, so the sender gives up at once.',
										`${id}-response`
									)}
									{@render select(
										'response',
										'Response',
										draft.response === 'return' ? 'return' : 'drop',
										[
											{ value: 'drop', label: 'Drop' },
											{ value: 'return', label: 'Return' }
										],
										setResponse
									)}
								</div>
							{/if}
						</div>
						<div class="grid gap-4 sm:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)]">
							<div class="min-w-0 space-y-2">
								{@render header(
									'interfaces',
									'Interfaces',
									draft.direction === 'in'
										? 'The interfaces traffic arrives on. Leave it empty to check every interface.'
										: 'The interfaces traffic leaves through. Leave it empty to check every interface.',
									`${id}-interfaces`
								)}
								<Select.Root
									type="multiple"
									value={draft.interfaces}
									onValueChange={(value) => {
										draft.interfaces = value;
										touched.interfaces = true;
									}}
									disabled={locked}
								>
									<Select.Trigger
										id="{id}-interfaces"
										class="bg-background dark:hover:bg-input/30 w-full"
										aria-invalid={problem('interfaces') ? true : undefined}
										aria-describedby={problem('interfaces') ? `${id}-interfaces-error` : undefined}
									>
										{#if draft.interfaces.length}
											<span class="truncate">
												{draft.interfaces
													.map((name) => choiceByValue.get(name)?.label ?? name)
													.join(', ')}
											</span>
										{:else}
											<span class="text-muted-foreground">Any Interface</span>
										{/if}
									</Select.Trigger>
									<Select.Content class="max-h-72">
										{#each choices as choice (choice.value)}
											<Select.Item
												value={choice.value}
												label={choice.label}
												disabled={Boolean(choice.blocked) &&
													!draft.interfaces.includes(choice.value)}
											>
												<div class="grid min-w-0">
													<span class="truncate">{choice.label}</span>
													<span class="text-muted-foreground truncate text-xs">
														{choice.blocked || choice.detail}
													</span>
												</div>
											</Select.Item>
										{/each}
									</Select.Content>
								</Select.Root>
							</div>
							<div class="min-w-0 space-y-2">
								{@render header(
									null,
									'Protocol',
									'Ports can only be matched for TCP and UDP. ICMP rules can match message types instead.',
									`${id}-protocol`
								)}
								{@render select('protocol', 'Protocol', draft.protocol, PROTOCOLS, (value) =>
									setProtocol(value as Protocol)
								)}
							</div>
							<div class="min-w-0 space-y-2">
								{@render header(
									'family',
									'Family',
									isICMP(draft.protocol)
										? 'ICMP is IPv4 only and ICMPv6 is IPv6 only.'
										: 'Whether the rule checks IPv4, IPv6 or both.',
									`${id}-family`
								)}
								{@render select(
									'family',
									'Family',
									effectiveFamily(draft),
									isICMP(draft.protocol)
										? [
												{
													value: effectiveFamily(draft),
													label: familyLabel(effectiveFamily(draft))
												}
											]
										: FAMILIES,
									(value) => (draft.family = value as Draft['family']),
									isICMP(draft.protocol)
								)}
							</div>
						</div>
						{#if isICMP(draft.protocol)}
							<div class="min-w-0 space-y-2">
								{@render header(
									'icmpTypes',
									'Message Types',
									'Only these ICMP message types match. Leave it empty to match all of them.',
									`${id}-icmpTypes`
								)}
								<Select.Root
									type="multiple"
									value={draft.icmpTypes}
									onValueChange={(value) => {
										draft.icmpTypes = value;
										touched.icmpTypes = true;
									}}
									disabled={locked}
								>
									<Select.Trigger
										id="{id}-icmpTypes"
										class="bg-background dark:hover:bg-input/30 w-full"
										aria-invalid={problem('icmpTypes') ? true : undefined}
										aria-describedby={problem('icmpTypes') ? `${id}-icmpTypes-error` : undefined}
									>
										{#if draft.icmpTypes.length}
											<span class="truncate">
												{draft.icmpTypes
													.map(
														(type) =>
															icmpOptions.find((option) => option.value === type)?.label ?? type
													)
													.join(', ')}
											</span>
										{:else}
											<span class="text-muted-foreground"
												>Any {protocolLabel(draft.protocol)} Type</span
											>
										{/if}
									</Select.Trigger>
									<Select.Content class="max-h-72">
										{#each icmpOptions as option (option.value)}
											<Select.Item value={option.value} label={option.label}>
												<span class="flex min-w-0 items-baseline gap-2">
													<span class="truncate">{option.label}</span>
													<span class="text-muted-foreground shrink-0 font-mono text-xs">
														{option.value}
													</span>
												</span>
											</Select.Item>
										{/each}
									</Select.Content>
								</Select.Root>
							</div>
						{/if}
						<div class="grid gap-4 sm:grid-cols-2">
							{@render selector(
								'source',
								'Source',
								'Where the traffic comes from: an address, a network, (interface) for that interface’s own addresses, or an object. Leave it empty for any.',
								addressObjects(objects, effectiveFamily(draft))
							)}
							{@render selector(
								'destination',
								'Destination',
								'Where the traffic is going: an address, a network, (interface) for that interface’s own addresses, or an object. Leave it empty for any.',
								addressObjects(objects, effectiveFamily(draft))
							)}
						</div>
						{#if usesPorts(draft.protocol)}
							<div class="grid gap-4 sm:grid-cols-2">
								{@render selector(
									'sourcePorts',
									'Source Ports',
									'The ports the traffic comes from, like 1024:65535. Leave it empty for any.',
									portObjects(objects)
								)}
								{@render selector(
									'destinationPorts',
									'Destination Ports',
									'The ports the traffic is going to, like 443 or 80, 443. Leave it empty for any.',
									portObjects(objects)
								)}
							</div>
						{/if}
					{/if}
					<div class="grid gap-2 {draft.kind === 'standard' ? 'sm:grid-cols-3' : ''}">
						{#if draft.kind === 'standard'}
							{@render toggle(
								'quick',
								'Quick',
								'A matching Quick rule decides at once and PF skips the rules below it. Without Quick, PF keeps going and the last matching rule decides.'
							)}
							{@render toggle(
								'log',
								'Log',
								'Matching traffic is written to the firewall log, so it shows up in Firewall Logs.'
							)}
						{/if}
						{@render toggle(
							'enabled',
							'Enabled',
							'Only enabled rules are put into the firewall. A disabled rule is kept but does nothing.'
						)}
					</div>
				</div>
			</ScrollArea>
			{#if warning}
				<p
					class="flex shrink-0 items-start gap-2 border-t border-amber-500/40 bg-amber-500/10 px-4 py-3 text-sm"
					role="note"
				>
					<span
						class="icon-[lucide--triangle-alert] mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400"
						aria-hidden="true"
					></span>
					<span class="min-w-0 break-words">
						{#if warning.self}
							This rule could block your own connection to Sylve ({connectionLabel}){warning.sourced
								? ', unless your address is outside its source'
								: ''}. Changes apply as soon as you save.
						{:else}
							This change could let {warning.by || 'another rule'} block your own connection to Sylve
							({connectionLabel}). Changes apply as soon as you save.
						{/if}
					</span>
				</p>
			{/if}
			{#if saveError}
				<div class="shrink-0 space-y-2 border-t px-4 py-3" role="alert">
					<p class="text-destructive text-sm break-words">{saveError}</p>
					{#if detail}
						<ScrollArea
							class="rounded-md border"
							fade
							scrollbarYClasses="hidden"
							viewportProps={{
								class: 'max-h-32',
								role: 'region',
								'aria-label': 'PF output',
								tabindex: 0
							}}
						>
							<pre class="p-2 font-mono text-xs break-words whitespace-pre-wrap">{detail}</pre>
						</ScrollArea>
					{/if}
				</div>
			{/if}
			{#if viewOnly}
				<p class="text-muted-foreground shrink-0 border-t p-4 text-sm">
					{managed
						? 'Sylve manages this rule, so it can’t be changed here.'
						: 'You can view this rule but not change it.'}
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
							{saved ? 'Save Changes' : 'Add Rule'}
						{/if}
					</Button>
				</div>
			{/if}
		</form>
	</Dialog.Content>
</Dialog.Root>
