<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createStaticRoute, updateStaticRoute } from '$lib/api/network/route';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { Iface } from '$lib/types/network/iface';
	import type { NetworkObject } from '$lib/types/network/object';
	import type { StaticRoute } from '$lib/types/network/route';
	import type { SwitchList } from '$lib/types/network/switch';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../Shares/shared';
	import {
		destinationObjects,
		draftFrom,
		familyOf,
		fieldError,
		gatewayObjects,
		interfaceChoices,
		isLinkLocal,
		problems,
		request,
		requestError,
		targetValue,
		type Draft,
		type Field,
		type Target
	} from './routes';
	import { typing } from '../../typing.svelte';

	let {
		hostname,
		route,
		preset,
		interfaces,
		switches,
		objects,
		fibs,
		readOnly = false,
		onClose,
		onSaved
	}: {
		hostname: string;
		route?: StaticRoute;
		preset?: Draft;
		interfaces: Iface[];
		switches: SwitchList | null;
		objects: NetworkObject[];
		fibs: number;
		readOnly?: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const lifetime = new AbortController();
	const saved = untrack(() => route);
	const initial = saved ? draftFrom(saved) : (untrack(() => preset) ?? draftFrom());

	let draft = $state<Draft>(structuredClone(initial));
	let touched = $state<Partial<Record<Field, boolean>>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let serverErrors = $state<Partial<Record<Field, { message: string; value: string }>>>({});
	let locked = $derived(saving || readOnly);
	let known = $derived(new Map(objects.map((object) => [object.id, object])));
	let issues = $derived(problems(draft, known));
	let valid = $derived(Object.values(issues).every((issue) => !issue));
	let changed = $derived(
		!saved || JSON.stringify(request(draft, known)) !== JSON.stringify(request(initial, known))
	);
	let choices = $derived(
		interfaceChoices(
			untrack(() => interfaces),
			untrack(() => switches),
			[initial.iface, initial.zone]
		)
	);
	let destinationFamily = $derived(familyOf(targetValue(draft.destination, known)));
	let gatewayValue = $derived(targetValue(draft.gateway, known));
	let scoped = $derived(
		('objectId' in draft.gateway && !gatewayValue && Boolean(draft.zone)) ||
			(familyOf(gatewayValue) === 'inet6' && isLinkLocal(gatewayValue))
	);
	let fibOptions = $derived(
		Array.from({ length: Math.max(fibs, draft.fib + 1) }, (_, index) => index)
	);

	onDestroy(() => lifetime.abort());

	function fieldValue(field: Field): string {
		const values: Record<Field, unknown> = {
			name: draft.name.trim(),
			description: draft.description.trim(),
			destination: [draft.destinationType, draft.destination, draft.fib],
			gateway: draft.gateway,
			zone: draft.zone,
			iface: draft.iface,
			fib: draft.fib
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
		if (field === 'gateway') return draft.nextHopMode === 'gateway';
		if (field === 'zone') return draft.nextHopMode === 'gateway' && scoped;
		if (field === 'iface') return draft.nextHopMode === 'interface';
		return true;
	}

	function reset() {
		draft = structuredClone(initial);
		touched = {};
		attempted = false;
		saveError = '';
		serverErrors = {};
	}

	function setDestinationType(type: Draft['destinationType']) {
		draft.destinationType = type;
		if ('objectId' in draft.destination) {
			const object = known.get(draft.destination.objectId);
			if (object && object.type !== (type === 'host' ? 'Host' : 'Network')) {
				draft.destination = { value: '' };
			}
		}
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
		const payload = request(draft, known);
		const fallback = saved ? 'The route couldn’t be saved.' : 'The route couldn’t be added.';
		try {
			const options = { hostname, signal: lifetime.signal };
			const response = saved
				? await updateStaticRoute(saved.id, payload, options)
				: await createStaticRoute(payload, options);
			if (lifetime.signal.aborted) return;
			if (!isAPIResponse(response) || response.status === 'success') {
				toast.success(saved ? `${payload.name} saved` : `${payload.name} added`, {
					position: 'bottom-center'
				});
				onSaved();
				onClose();
				return;
			}
			if (errorCode(response) === 'static_route_not_found') {
				toast.error(`${payload.name} no longer exists.`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			const detail = fieldError(response, draft.nextHopMode);
			if (detail && shown(detail.field)) {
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

{#snippet header(field: Field, text: string, help: string, labelFor?: string)}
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

{#snippet targetField(
	field: 'destination' | 'gateway',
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
					aria-label="Type an address instead"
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
				disabled={locked}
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

{#snippet interfaceSelect(field: 'iface' | 'zone', value: string, label: string)}
	{@const selected = choices.find((choice) => choice.value === value)}
	<Select.Root
		type="single"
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
			aria-label={label}
			aria-invalid={problem(field) ? true : undefined}
			aria-describedby={problem(field) ? `${id}-${field}-error` : undefined}
		>
			{#if selected}
				<span class="flex min-w-0 items-baseline gap-2">
					<span class="truncate">{selected.label}</span>
					{#if selected.label !== selected.value}
						<span class="text-muted-foreground truncate font-mono text-xs">{selected.value}</span>
					{/if}
				</span>
			{:else}
				<span class="text-muted-foreground">Choose an Interface</span>
			{/if}
		</Select.Trigger>
		<Select.Content>
			{#each choices as choice (choice.value)}
				<Select.Item value={choice.value} label={choice.label} disabled={Boolean(choice.blocked)}>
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
								? readOnly
									? saved.name
									: `Edit Route — ${saved.name}`
								: preset
									? 'New Return Route'
									: 'New Route'}
						</span>
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						{saved
							? `The static route ${saved.name}.`
							: 'Send traffic for a network or host through a gateway or interface.'}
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
					'aria-label': 'Route settings',
					tabindex: 0
				}}
			>
				<div class="space-y-5 p-4">
					<div class="grid gap-4 sm:grid-cols-[minmax(0,1fr)_10rem]">
						<div class="min-w-0 space-y-2">
							{@render header('name', 'Name', 'How the route is shown in Sylve.', `${id}-name`)}
							<Input
								id="{id}-name"
								value={draft.name}
								placeholder="Branch Office"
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
								'fib',
								'FIB',
								'The routing table the route goes into. Table 0 is the one the host uses unless a jail, WireGuard client or rule picks another.',
								`${id}-fib`
							)}
							<Select.Root
								type="single"
								value={String(draft.fib)}
								onValueChange={(value) => {
									draft.fib = Number(value);
									touched.fib = true;
								}}
								disabled={locked || fibOptions.length < 2}
							>
								<Select.Trigger
									id="{id}-fib"
									class="bg-background dark:hover:bg-input/30 w-full"
									aria-invalid={problem('fib') ? true : undefined}
									aria-describedby={problem('fib') ? `${id}-fib-error` : undefined}
								>
									{draft.fib === 0 ? '0 (Main)' : draft.fib}
								</Select.Trigger>
								<Select.Content>
									{#each fibOptions as fib (fib)}
										<Select.Item value={String(fib)} label={fib === 0 ? '0 (Main)' : String(fib)} />
									{/each}
								</Select.Content>
							</Select.Root>
						</div>
					</div>
					<div class="min-w-0 space-y-2">
						{@render header(
							'description',
							'Description',
							'Optional notes about what the route is for.',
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
					<section class="space-y-3">
						{@render header(
							'destination',
							'Destination',
							'Where the traffic is going. Use 0.0.0.0/0 or ::/0 for a default route. IPv4 or IPv6 follows from the address.',
							'value' in draft.destination ? `${id}-destination` : undefined
						)}
						{@render cards(
							'destination-type',
							'Destination type',
							draft.destinationType,
							[
								{ value: 'network', label: 'Network', description: 'A range, like 10.20.0.0/16' },
								{ value: 'host', label: 'Host', description: 'A single address' }
							],
							(value) => setDestinationType(value as Draft['destinationType'])
						)}
						{@render targetField(
							'destination',
							draft.destination,
							destinationObjects(objects, draft.destinationType),
							draft.destinationType === 'host' ? '10.20.0.5' : '10.20.0.0/16',
							(value) => (draft.destination = value)
						)}
					</section>
					<section class="space-y-3">
						<div class="flex min-h-5 items-center justify-between gap-2">
							<span class="text-sm leading-none font-medium">Next Hop</span>
							{@render hint(
								'Next Hop',
								'A gateway is a router the traffic is handed to. An interface sends it straight out, for destinations reachable on that link.'
							)}
						</div>
						{@render cards(
							'next-hop',
							'Next hop',
							draft.nextHopMode,
							[
								{ value: 'gateway', label: 'Gateway', description: 'Hand it to a router' },
								{ value: 'interface', label: 'Interface', description: 'Send it straight out' }
							],
							(value) => (draft.nextHopMode = value as Draft['nextHopMode'])
						)}
						{#if draft.nextHopMode === 'gateway'}
							<div class="min-w-0 space-y-2">
								{@render header(
									'gateway',
									'Gateway',
									'The router’s address. It must be the same family as the destination.',
									'value' in draft.gateway ? `${id}-gateway` : undefined
								)}
								{@render targetField(
									'gateway',
									draft.gateway,
									gatewayObjects(objects, destinationFamily),
									destinationFamily === 'inet6' ? 'fe80::1' : '10.0.0.1',
									(value) => (draft.gateway = value)
								)}
							</div>
							{#if scoped}
								<div class="min-w-0 space-y-2">
									{@render header(
										'zone',
										'Scope',
										'An fe80:: address is only unique on one link, so pick the interface the router is on.',
										`${id}-zone`
									)}
									{@render interfaceSelect('zone', draft.zone, 'Scope interface')}
								</div>
							{/if}
						{:else}
							<div class="min-w-0 space-y-2">
								{@render header(
									'iface',
									'Interface',
									'The interface the traffic leaves through.',
									`${id}-iface`
								)}
								{@render interfaceSelect('iface', draft.iface, 'Interface')}
							</div>
						{/if}
					</section>
					<div class="flex min-h-9 items-center justify-between gap-3 rounded-md border px-3 py-2">
						<div class="flex min-w-0 items-center gap-2.5">
							<Checkbox
								id="{id}-enabled"
								checked={draft.enabled}
								disabled={locked}
								onCheckedChange={(value) => (draft.enabled = value === true)}
							/>
							<Label for="{id}-enabled" class="leading-snug">Enabled</Label>
						</div>
						{@render hint(
							'Enabled',
							'Only enabled routes are put in the routing table. A disabled route is kept but does nothing.'
						)}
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
					You can view this route but not change it.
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
							{saved ? 'Save Changes' : 'Add Route'}
						{/if}
					</Button>
				</div>
			{/if}
		</form>
	</Dialog.Content>
</Dialog.Root>
