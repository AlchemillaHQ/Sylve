<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		attachNetwork,
		updateNetwork,
		type NetworkAttachRequest,
		type NetworkUpdateRequest
	} from '$lib/api/vm/network';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { NetworkObject } from '$lib/types/network/object';
	import type { VM, VMNetwork } from '$lib/types/vm/vm';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import type { Choice as SwitchChoice } from '../../Create/create';
	import FieldBlock from '../../Create/Field.svelte';
	import EditDialog from '../EditDialog.svelte';
	import Picker from '../Storage/Picker.svelte';
	import {
		EMULATIONS,
		emulationLabel,
		freeMacs,
		macOf,
		nicProblem,
		switchLabel,
		switchOf,
		type Emulation,
		type Field
	} from './network';

	let {
		hostname,
		vm,
		nic,
		switches,
		objects,
		onClose,
		onSaved
	}: {
		hostname: string;
		vm: VM;
		nic: VMNetwork | null;
		switches: SwitchChoice[];
		objects: NetworkObject[];
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const owner = untrack(() => vm);
	const card = untrack(() => nic);
	const current = card ? switchOf(card) : '';
	const mac = card ? macOf(card) : null;

	let draft = $state({
		switchName: current,
		emulation: (card?.emulation ?? 'e1000') as string,
		mac: card ? 'keep' : 'auto'
	});
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ field: Field; message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	let switchChoices = $derived(
		switches.map((choice) =>
			card && choice.value === current ? { ...choice, blocked: '' } : choice
		)
	);
	let chosenSwitch = $derived(switchChoices.find((choice) => choice.value === draft.switchName));
	let macChoices = $derived([
		...(card
			? [
					{
						value: 'keep',
						label: mac?.name || mac?.address || 'Current Address',
						detail: mac?.name && mac.address ? `${mac.address} · Current` : 'Current'
					},
					{ value: 'auto', label: 'Generate a New One' }
				]
			: [{ value: 'auto', label: 'Generate Automatically' }]),
		...freeMacs(objects, card?.macId ?? null)
	]);
	let emulations = $derived([
		...Object.entries(EMULATIONS).map(([value, label]) => ({ value, label })),
		...(card && !(card.emulation in EMULATIONS)
			? [{ value: card.emulation, label: emulationLabel(card.emulation) }]
			: [])
	]);

	let changes = $derived.by(() => {
		const next: NetworkUpdateRequest = {};
		if (draft.switchName !== current) next.switchName = draft.switchName;
		if (card && draft.emulation !== card.emulation) next.emulation = draft.emulation as Emulation;
		if (draft.mac === 'auto') next.macId = 0;
		else if (draft.mac !== 'keep') next.macId = Number(draft.mac);
		return next;
	});
	let changed = $derived(!card || Object.keys(changes).length > 0);

	let issues = $derived.by(() => {
		const found: Partial<Record<Field, string>> = {};
		if (!draft.switchName) found.switch = 'Required';
		else if (draft.switchName !== current) {
			if (!chosenSwitch) found.switch = 'It isn’t on this node';
			else if (chosenSwitch.blocked) found.switch = chosenSwitch.blocked;
		}
		if (!(draft.emulation in EMULATIONS) && (!card || draft.emulation !== card.emulation)) {
			found.emulation = 'Required';
		}
		if (!macChoices.some((choice) => choice.value === draft.mac)) {
			found.mac = 'It no longer exists';
		}
		return found;
	});

	function value(field: Field): string {
		if (field === 'switch') return draft.switchName;
		if (field === 'emulation') return draft.emulation;
		return draft.mac;
	}

	function problem(field: Field): string {
		if (rejected?.field === field && rejected.value === value(field)) return rejected.message;
		const issue = issues[field] ?? '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	function described(field: Field): string | undefined {
		return problem(field) ? `${id}-${field}-error` : undefined;
	}

	function request() {
		if (card) return updateNetwork(owner.rid, card.id, changes, { hostname });
		const body: NetworkAttachRequest = {
			switchName: draft.switchName,
			emulation: draft.emulation as Emulation,
			macId: draft.mac === 'auto' ? 0 : Number(draft.mac)
		};
		return attachNetwork(owner.rid, body, { hostname });
	}

	async function submit() {
		attempted = true;
		if (saving || Object.keys(issues).length > 0 || !changed) return;
		saving = true;
		saveError = '';
		const fallback = card ? 'The changes couldn’t be saved.' : 'The network couldn’t be added.';
		try {
			const result = await request();
			if (closed) return;
			if (!isAPIResponse(result)) {
				const label = chosenSwitch?.label ?? draft.switchName;
				toast.success(card ? `${label} network saved` : `${label} added to ${owner.name}`, {
					position: 'bottom-center'
				});
				onSaved();
				onClose();
				return;
			}
			const issue = nicProblem(result, fallback);
			if (issue.field) {
				rejected = { field: issue.field, message: issue.message, value: value(issue.field) };
			} else {
				saveError = issue.message;
			}
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

{#snippet choiceItem(choice: SwitchChoice)}
	<Select.Item value={choice.value} label={choice.label} disabled={Boolean(choice.blocked)}>
		<div class="grid min-w-0">
			<span class="truncate">{choice.label}</span>
			{#if choice.blocked || choice.detail}
				<span class="text-muted-foreground truncate text-xs">{choice.blocked || choice.detail}</span
				>
			{/if}
		</div>
	</Select.Item>
{/snippet}

<EditDialog
	title={card ? `Edit Network — ${switchLabel(card)}` : `Add Network — ${owner.name}`}
	icon="icon-[lucide--ethernet-port]"
	description={card ? 'Settings for this network card.' : `Add a network card to ${owner.name}.`}
	size="sm:max-w-xl"
	action={card ? 'Save Changes' : 'Add Network'}
	busy={card ? 'Saving…' : 'Adding…'}
	{saving}
	{changed}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-switch"
		label="Switch"
		help="The network the card connects to. User Mode (SLIRP) gives outbound access only."
		error={problem('switch')}
	>
		<Select.Root
			type="single"
			value={draft.switchName}
			onValueChange={(next) => {
				draft.switchName = next;
				touched.add('switch');
			}}
			disabled={saving}
		>
			<Select.Trigger
				id="{id}-switch"
				class="bg-background dark:hover:bg-input/30 w-full"
				aria-invalid={problem('switch') ? true : undefined}
				aria-describedby={described('switch')}
			>
				<span class="truncate {draft.switchName ? '' : 'text-muted-foreground'}">
					{chosenSwitch?.label ??
						(card && draft.switchName === current ? switchLabel(card) : 'Choose a Switch')}
				</span>
			</Select.Trigger>
			<Select.Content class="max-h-72">
				{#each switchChoices as choice (choice.value)}
					{@render choiceItem(choice)}
				{/each}
			</Select.Content>
		</Select.Root>
	</FieldBlock>

	<div class="grid gap-4 sm:grid-cols-2">
		<FieldBlock
			id="{id}-emulation"
			label="Emulation"
			help="The network card the guest sees. Intel E1000 works almost everywhere; VirtIO is faster but needs drivers on some guests."
			error={problem('emulation')}
		>
			<Select.Root
				type="single"
				value={draft.emulation}
				onValueChange={(next) => (draft.emulation = next)}
				disabled={saving}
			>
				<Select.Trigger
					id="{id}-emulation"
					class="bg-background dark:hover:bg-input/30 w-full"
					aria-invalid={problem('emulation') ? true : undefined}
					aria-describedby={described('emulation')}
				>
					{emulationLabel(draft.emulation)}
				</Select.Trigger>
				<Select.Content>
					{#each emulations as choice (choice.value)}
						<Select.Item value={choice.value} label={choice.label} />
					{/each}
				</Select.Content>
			</Select.Root>
		</FieldBlock>
		<FieldBlock
			id="{id}-mac"
			label="MAC Address"
			help={card
				? 'Keep the current address, let Sylve generate a new one, or pick a free MAC object from Network › Objects.'
				: 'A free MAC object from Network › Objects, or leave it to Sylve to generate one.'}
			error={problem('mac')}
		>
			<Picker
				id="{id}-mac"
				value={draft.mac}
				choices={macChoices}
				placeholder="Choose a MAC Address"
				search="Search MAC objects…"
				empty="No free MAC objects."
				icon="icon-[lucide--fingerprint]"
				disabled={saving}
				invalid={Boolean(problem('mac'))}
				describedby={described('mac')}
				onChange={(next) => {
					draft.mac = next;
					touched.add('mac');
				}}
			/>
		</FieldBlock>
	</div>
</EditDialog>
