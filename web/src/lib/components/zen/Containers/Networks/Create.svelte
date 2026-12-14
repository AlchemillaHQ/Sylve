<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createContainerNetwork } from '$lib/api/container/resources';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { ContainerNetwork } from '$lib/types/container/container';
	import type { SwitchList } from '$lib/types/network/switch';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import Segmented from '../Spec/Segmented.svelte';
	import {
		allSwitches,
		bridgeOf,
		problems,
		serverProblem,
		switchDefaults,
		type Field,
		type Form
	} from './networks';

	let {
		hostname,
		networks,
		switches,
		onClose,
		onCreated
	}: {
		hostname: string;
		networks: ContainerNetwork[];
		switches: SwitchList | null;
		onClose: () => void;
		onCreated: () => void;
	} = $props();

	const id = $props.id();
	const host = untrack(() => hostname);
	const choices = untrack(() => allSwitches(switches));

	let form = $state<Form>({
		name: '',
		kind: 'nat',
		switch: '',
		subnet: '',
		gateway: '',
		rangeStart: '',
		rangeEnd: ''
	});
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');
	let detail = $state('');
	let serverErrors = $state<Partial<Record<Field, { message: string; value: string }>>>({});
	let closed = false;

	let issues = $derived(problems(form, networks));
	let valid = $derived(Object.keys(issues).length === 0);
	let onSwitch = $derived(form.kind === 'switch');

	onDestroy(() => (closed = true));

	function problem(field: Field): string {
		const server = serverErrors[field];
		if (server && server.value === form[field]) return server.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	function chooseSwitch(name: string) {
		form.switch = name;
		const entry = choices.find((choice) => choice.name === name);
		if (!entry) return;
		const defaults = switchDefaults(entry);
		if (!form.subnet.trim()) form.subnet = defaults.subnet;
		if (!form.gateway.trim()) form.gateway = defaults.gateway;
	}

	async function save() {
		attempted = true;
		if (saving || !valid) return;
		saving = true;
		error = '';
		detail = '';
		try {
			const result = await createContainerNetwork(
				{
					name: form.name.trim(),
					switch: onSwitch ? form.switch : '',
					subnet: form.subnet.trim(),
					gateway: form.gateway.trim(),
					rangeStart: form.rangeStart.trim(),
					rangeEnd: form.rangeEnd.trim()
				},
				host
			);
			if (closed) return;
			if (isAPIResponse(result)) {
				const found = serverProblem(result, form);
				if (found.field) {
					serverErrors[found.field] = { message: found.message, value: form[found.field] };
				} else {
					error = found.message;
					detail = found.detail;
				}
				return;
			}
			toast.success(`Created ${result.name}`, { position: 'bottom-center' });
			onCreated();
			onClose();
		} catch {
			if (!closed) error = 'The network couldn’t be created.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

{#snippet text(field: Field, label: string, help: string, placeholder: string)}
	<FieldBlock id="{id}-{field}" {label} {help} error={problem(field)}>
		<Input
			id="{id}-{field}"
			bind:value={form[field]}
			{placeholder}
			autocomplete="off"
			spellcheck="false"
			class={field === 'name' ? '' : 'font-mono placeholder:font-sans'}
			disabled={saving}
			onblur={() => touched.add(field)}
			aria-invalid={problem(field) ? true : undefined}
		/>
	</FieldBlock>
{/snippet}

<EditDialog
	title="New Network"
	icon="icon-[lucide--network]"
	description="Make a network for containers to join."
	{saving}
	changed={!(attempted && !valid)}
	{error}
	{detail}
	action="Create Network"
	busy="Creating…"
	onSubmit={() => void save()}
	{onClose}
>
	{@render text(
		'name',
		'Name',
		'Containers on the same network reach each other by name. Letters, digits and hyphens.',
		'Name'
	)}
	<FieldBlock
		id="{id}-kind"
		label="Connection"
		help="NAT gives the network a private subnet behind the node: containers reach out through the node, and you publish ports to reach them. On a switch, containers join that switch’s network with addresses of their own."
		labelFor={false}
	>
		<Segmented
			label="Connection"
			options={[
				{ value: 'nat', label: 'NAT' },
				{
					value: 'switch',
					label: 'Switch'
				}
			]}
			value={form.kind}
			disabled={saving}
			onChange={(value) => (form.kind = value as Form['kind'])}
		/>
	</FieldBlock>
	{#if onSwitch}
		<FieldBlock
			id="{id}-switch"
			label="Switch"
			help="The switch whose network the containers join."
			error={problem('switch')}
		>
			<Select.Root type="single" value={form.switch} disabled={saving} onValueChange={chooseSwitch}>
				<Select.Trigger
					id="{id}-switch"
					class="bg-background h-9 w-full dark:hover:bg-input/30"
					aria-invalid={problem('switch') ? true : undefined}
				>
					<span class="truncate {form.switch ? '' : 'text-muted-foreground'}">
						{form.switch || 'Choose a Switch'}
					</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					{#each choices as entry (`${'bridgeName' in entry ? 'standard' : 'manual'}-${entry.id}`)}
						<Select.Item value={entry.name} label={entry.name}>
							{entry.name}
							<span class="text-muted-foreground ml-auto font-mono text-xs">
								{bridgeOf(entry)}
							</span>
						</Select.Item>
					{:else}
						<p class="text-muted-foreground px-2 py-1.5 text-sm">No switches on this node.</p>
					{/each}
				</Select.Content>
			</Select.Root>
		</FieldBlock>
	{/if}
	<div class="grid gap-4 sm:grid-cols-2">
		{@render text(
			'subnet',
			'Subnet',
			onSwitch
				? 'The switch network’s subnet, in CIDR form.'
				: 'A private IPv4 subnet in CIDR form. Leave it empty for the next free 10.89.x.0/24.',
			onSwitch ? 'Subnet' : 'Automatic'
		)}
		{@render text(
			'gateway',
			'Gateway',
			onSwitch
				? 'The router on the switch network.'
				: 'The node’s address on the network. Leave it empty for the subnet’s first address.',
			onSwitch ? 'Gateway' : 'Automatic'
		)}
		{@render text(
			'rangeStart',
			'First Address',
			onSwitch
				? 'Containers get addresses from this range. Pick one your network’s DHCP server doesn’t hand out. Leave both empty to use the whole subnet.'
				: 'Containers get addresses from this range. Leave both empty to use the whole subnet.',
			'Optional'
		)}
		{@render text('rangeEnd', 'Last Address', 'The last address containers can get.', 'Optional')}
	</div>
</EditDialog>
