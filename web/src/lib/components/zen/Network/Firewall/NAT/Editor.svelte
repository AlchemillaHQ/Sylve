<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createFirewallNATRule, updateFirewallNATRule } from '$lib/api/network/firewall';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { Iface } from '$lib/types/network/iface';
	import type { NetworkObject } from '$lib/types/network/object';
	import type { SwitchList } from '$lib/types/network/switch';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, tick, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../../Shares/shared';
	import {
		addressFamily,
		addressObjects,
		effectiveFamily,
		FAMILIES,
		familyLabel,
		firewallInterfaceChoices,
		isICMP,
		objectSummary,
		portObjects,
		positionAfter,
		positionPriority,
		PROTOCOLS,
		summaryText,
		targetRaw,
		usesPorts,
		validationDetail,
		type Position,
		type Protocol
	} from '../rules';
	import {
		draftFrom,
		fieldError,
		KINDS,
		problems,
		request,
		requestError,
		targetObjects,
		translates,
		type Draft,
		type Field,
		type Kind,
		type Rule
	} from './nat';
	import { typing } from '../../../typing.svelte';

	let {
		hostname,
		kind,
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
		kind: Kind;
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
	const meta = KINDS.find((entry) => entry.value === untrack(() => kind)) ?? KINDS[0];
	const initial: Draft = original
		? { ...draftFrom(original, meta.value), name: `${original.name} (Copy)` }
		: draftFrom(saved, meta.value);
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
		[...initial.interfaces, ...initial.ingress]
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
	let dnat = $derived(draft.kind === 'dnat');
	let routed = $derived(!dnat && draft.policyRouting);
	let fqdnTarget = $derived(
		translates(draft) &&
			'objectId' in draft.target &&
			known.get(draft.target.objectId)?.type === 'FQDN'
	);

	onDestroy(() => lifetime.abort());

	function fieldValue(field: Field): string {
		const values: Record<Field, unknown> = {
			name: draft.name.trim(),
			description: draft.description.trim(),
			interfaces: [draft.interfaces, draft.policyRouting],
			family: [
				draft.protocol,
				draft.family,
				draft.source,
				draft.destination,
				draft.target,
				draft.policyRouting
			],
			source: [draft.source, draft.family, draft.protocol],
			destination: [draft.destination, draft.source, draft.family, draft.protocol],
			destinationPorts: draft.destinationPorts,
			target: [
				draft.target,
				draft.translate,
				draft.scope,
				draft.handling,
				draft.source,
				draft.destination,
				draft.family,
				draft.protocol
			],
			redirectPorts: [draft.redirectPorts, draft.destinationPorts],
			gateway: [draft.gateway, draft.family, draft.protocol],
			ingress: [draft.ingress, draft.policyRouting]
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
		if (field === 'destinationPorts' || field === 'redirectPorts') {
			return dnat && usesPorts(draft.protocol);
		}
		if (field === 'target') return translates(draft);
		if (field === 'gateway' || field === 'ingress') return routed;
		return true;
	}

	function check(key: 'pass' | 'log' | 'enabled' | 'policyRouting', value: boolean) {
		draft[key] = value;
		if (key === 'policyRouting' && value && effectiveFamily(draft) === 'any') {
			draft.family =
				addressFamily(draft.gateway.trim()) ?? addressFamily(targetRaw(draft.source)) ?? 'inet';
		}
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
				? await updateFirewallNATRule(saved.id, payload, options)
				: await createFirewallNATRule(payload, options);
			if (lifetime.signal.aborted) return;
			if (!isAPIResponse(response) || response.status === 'success') {
				toast.success(saved ? `${payload.name} saved` : `${payload.name} added`, {
					position: 'bottom-center'
				});
				onSaved();
				onClose();
				return;
			}
			if (errorCode(response) === 'firewall_nat_rule_not_found') {
				toast.error(`${payload.name} no longer exists.`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			const found = fieldError(response, draft, known, (name) =>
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

{#snippet interfacePicker(field: 'interfaces' | 'ingress', empty: string)}
	{@const value = draft[field]}
	<Select.Root
		type="multiple"
		{value}
		onValueChange={(next) => {
			draft[field] = next;
			touched[field] = true;
		}}
		disabled={locked}
	>
		<Select.Trigger
			id="{id}-{field}"
			class="bg-background dark:hover:bg-input/30 w-full"
			aria-invalid={problem(field) ? true : undefined}
			aria-describedby={problem(field) ? `${id}-${field}-error` : undefined}
		>
			{#if value.length}
				<span class="truncate">
					{value.map((name) => choiceByValue.get(name)?.label ?? name).join(', ')}
				</span>
			{:else}
				<span class="text-muted-foreground">{empty}</span>
			{/if}
		</Select.Trigger>
		<Select.Content class="max-h-72">
			{#each choices as choice (choice.value)}
				<Select.Item
					value={choice.value}
					label={choice.label}
					disabled={Boolean(choice.blocked) && !value.includes(choice.value)}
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
	field: 'source' | 'destination' | 'destinationPorts' | 'target' | 'redirectPorts',
	title: string,
	help: string,
	placeholder: string,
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
					{placeholder}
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
										if (field === 'target' && object.type !== 'FQDN') {
											draft.scope = 'all';
											draft.handling = 'single';
										}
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

{#snippet toggle(key: 'pass' | 'log' | 'enabled' | 'policyRouting', label: string, help: string)}
	<div class="flex min-h-9 items-center justify-between gap-3 rounded-md border px-3 py-2">
		<div class="flex min-w-0 items-center gap-2.5">
			<Checkbox
				id="{id}-{key}"
				checked={draft[key]}
				disabled={locked}
				onCheckedChange={(value) => check(key, value === true)}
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
							{saved ? (viewOnly ? saved.name : `Edit Rule — ${saved.name}`) : `New ${meta.noun}`}
						</span>
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						{saved
							? `The firewall NAT rule ${saved.name}.`
							: dnat
								? 'Send traffic that reaches this node on to another host.'
								: draft.kind === 'snat'
									? 'Rewrite the source address of traffic leaving through an interface.'
									: 'Map one inside address to one outside address, both ways.'}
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
					<div class="grid gap-4 {saved ? 'sm:grid-cols-2' : 'sm:grid-cols-3'}">
						<div class="min-w-0 space-y-2">
							{@render header('name', 'Name', 'How the rule is shown in Sylve.', `${id}-name`)}
							<Input
								id="{id}-name"
								value={draft.name}
								placeholder={dnat
									? 'Forward HTTPS'
									: draft.kind === 'snat'
										? 'Masquerade LAN'
										: 'Map Web Server'}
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
									'Where the rule goes in the list. PF checks these rules from top to bottom and uses the first one that matches.',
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
					<div class="grid gap-4 sm:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)]">
						<div class="min-w-0 space-y-2">
							{@render header(
								'interfaces',
								'Interfaces',
								dnat
									? 'The interfaces the traffic to forward arrives on.'
									: draft.kind === 'snat'
										? 'The interfaces traffic leaves through. Only traffic leaving through them is translated.'
										: 'The interfaces the mapped traffic leaves and arrives through.',
								`${id}-interfaces`
							)}
							{@render interfacePicker('interfaces', 'Pick Interfaces')}
						</div>
						<div class="min-w-0 space-y-2">
							{@render header(
								null,
								'Protocol',
								dnat
									? 'Ports can only be matched for TCP and UDP.'
									: 'Only traffic of this protocol is translated.',
								`${id}-protocol`
							)}
							{@render select(
								'protocol',
								'Protocol',
								draft.protocol,
								PROTOCOLS,
								(value) => (draft.protocol = value as Protocol)
							)}
						</div>
						<div class="min-w-0 space-y-2">
							{@render header(
								'family',
								'Family',
								isICMP(draft.protocol)
									? 'ICMP is IPv4 only and ICMPv6 is IPv6 only.'
									: routed
										? 'Policy routing needs IPv4 or IPv6, to match the gateway.'
										: 'Whether the rule applies to IPv4, IPv6 or both.',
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
					<div class="grid gap-4 sm:grid-cols-2">
						{@render selector(
							'source',
							'Source',
							draft.kind === 'binat'
								? 'The inside host to map: one address like 10.0.0.5, (interface) for that interface’s address, or a Host or FQDN object.'
								: dnat
									? 'Only forward traffic from here: an address, a network, (interface) for that interface’s own addresses, or an object. Leave it empty for any.'
									: 'The traffic to translate, by where it comes from: an address, a network, (interface) for that interface’s own addresses, or an object. Leave it empty for any.',
							draft.kind === 'binat' ? 'IP Address or Object' : 'Any',
							draft.kind === 'binat'
								? targetObjects(objects, effectiveFamily(draft))
								: addressObjects(objects, effectiveFamily(draft))
						)}
						{@render selector(
							'destination',
							'Destination',
							dnat
								? 'The address the traffic is sent to, usually this node’s own, like (igb0). Leave it empty for any.'
								: 'Only translate traffic going here: an address, a network, (interface) for that interface’s own addresses, or an object. Leave it empty for any.',
							'Any',
							addressObjects(objects, effectiveFamily(draft))
						)}
					</div>
					{#if dnat && usesPorts(draft.protocol)}
						<div class="grid gap-4 sm:grid-cols-2">
							{@render selector(
								'destinationPorts',
								'Destination Ports',
								'The ports the traffic is sent to, like 443 or 80, 443. Leave it empty for any.',
								'Any',
								portObjects(objects)
							)}
							{@render selector(
								'redirectPorts',
								'Redirect Port',
								'The port on the target to send the traffic to, like 8443, or a range like 8000:8010. Leave it empty to keep the original port.',
								'Same Port',
								portObjects(objects)
							)}
						</div>
					{/if}
					<div class="grid gap-4 {!dnat && draft.translate === 'address' ? 'sm:grid-cols-2' : ''}">
						{#if dnat}
							{@render selector(
								'target',
								'Forward To',
								'The host to send the traffic to: an IP address like 10.0.0.10, (interface) for that interface’s address, or a Host or FQDN object.',
								'IP Address or Object',
								targetObjects(objects, effectiveFamily(draft))
							)}
						{:else}
							<div class="min-w-0 space-y-2">
								{@render header(
									null,
									'Translate To',
									draft.kind === 'snat'
										? 'Interface Address uses the address of the interface the traffic leaves through, and follows it when it changes. Specific Address uses the address you give.'
										: 'The outside address the host is mapped to: the address of the interface, or a specific one.',
									`${id}-translate`
								)}
								{@render select(
									'translate',
									'Translate To',
									draft.translate,
									[
										{ value: 'interface', label: 'Interface Address' },
										{ value: 'address', label: 'Specific Address' }
									],
									(value) => (draft.translate = value as Draft['translate'])
								)}
							</div>
							{#if draft.translate === 'address'}
								{@render selector(
									'target',
									'Address',
									'The address to translate to: an IP address like 203.0.113.10, (interface) for that interface’s address, or a Host or FQDN object.',
									'IP Address or Object',
									targetObjects(objects, effectiveFamily(draft))
								)}
							{/if}
						{/if}
					</div>
					{#if fqdnTarget}
						<div class="grid gap-4 {draft.kind === 'binat' ? '' : 'sm:grid-cols-2'}">
							<div class="min-w-0 space-y-2">
								{@render header(
									null,
									'Address Scope',
									'Which of the name’s addresses can be used: all of them, only private ones or only public ones.',
									`${id}-scope`
								)}
								{@render select(
									'scope',
									'Address Scope',
									draft.scope,
									[
										{ value: 'all', label: 'All Addresses' },
										{ value: 'private', label: 'Private Only' },
										{ value: 'public', label: 'Public Only' }
									],
									(value) => (draft.scope = value as Draft['scope'])
								)}
							</div>
							{#if draft.kind !== 'binat'}
								<div class="min-w-0 space-y-2">
									{@render header(
										null,
										'Handling',
										'Single Address needs the name to resolve to one usable address. Round Robin spreads connections across all of them.',
										`${id}-handling`
									)}
									{@render select(
										'handling',
										'Handling',
										draft.handling,
										[
											{ value: 'single', label: 'Single Address' },
											{ value: 'round_robin', label: 'Round Robin' }
										],
										(value) => (draft.handling = value as Draft['handling'])
									)}
								</div>
							{/if}
						</div>
					{/if}
					{#if !dnat}
						<div class="space-y-4">
							{@render toggle(
								'policyRouting',
								'Policy Routing',
								'Sends matching traffic out through this rule’s interface and a gateway you pick, whatever the routing table says. PF lets that traffic through without checking Traffic Rules.'
							)}
							{#if routed}
								<div class="grid gap-4 sm:grid-cols-2">
									<div class="min-w-0 space-y-2">
										{@render header(
											'gateway',
											'Gateway',
											'The next hop for the routed traffic, like 198.51.100.1. It must be an address of the rule’s family.',
											`${id}-gateway`
										)}
										<Input
											id="{id}-gateway"
											value={draft.gateway}
											placeholder="IP Address"
											class="font-mono"
											disabled={locked}
											autocomplete="off"
											spellcheck={false}
											oninput={(event) => (draft.gateway = event.currentTarget.value)}
											onblur={() => (touched.gateway = true)}
											aria-invalid={problem('gateway') ? true : undefined}
											aria-describedby={problem('gateway') ? `${id}-gateway-error` : undefined}
										/>
									</div>
									<div class="min-w-0 space-y-2">
										{@render header(
											'ingress',
											'Arrives On',
											'Only route traffic that arrives on these interfaces. Leave it empty for any.',
											`${id}-ingress`
										)}
										{@render interfacePicker('ingress', 'Any Interface')}
									</div>
								</div>
							{/if}
						</div>
					{/if}
					<div class="grid gap-2 {dnat ? 'sm:grid-cols-3' : 'sm:grid-cols-2'}">
						{#if dnat}
							{@render toggle(
								'pass',
								'Pass Forwarded Traffic',
								'Forwarded traffic is let through without checking Traffic Rules. Without it, a Traffic Rule must let the traffic through to the target.'
							)}
						{/if}
						{@render toggle(
							'log',
							'Log',
							'Matching traffic is written to the firewall log, so it shows up in Firewall Logs.'
						)}
						{@render toggle(
							'enabled',
							'Enabled',
							'Only enabled rules are put into the firewall. A disabled rule is kept but does nothing.'
						)}
					</div>
				</div>
			</ScrollArea>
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
