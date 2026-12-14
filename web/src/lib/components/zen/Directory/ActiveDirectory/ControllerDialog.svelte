<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Input } from '$lib/components/ui/input/index.js';
	import type { ActiveDirectory } from '$lib/types/directory-services';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { hostProblem, inputOf, save, siteProblem } from './ad';

	let {
		hostname,
		ad,
		onClose,
		onSaved
	}: {
		hostname: string;
		ad: ActiveDirectory;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	type Field = 'domainController' | 'site';

	const id = $props.id();
	const host = untrack(() => hostname);
	const current = untrack(() => ad);
	let closed = false;

	let form = $state({ domainController: current.domainController, site: current.site });
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');

	let issues = $derived<Partial<Record<Field, string>>>(
		Object.fromEntries(
			[
				['domainController', hostProblem(form.domainController)],
				['site', siteProblem(form.site)]
			].filter(([, issue]) => issue)
		)
	);
	let valid = $derived(Object.keys(issues).length === 0);
	let changed = $derived(
		form.domainController.trim() !== current.domainController || form.site.trim() !== current.site
	);

	onDestroy(() => (closed = true));

	function problem(field: Field): string {
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		return attempted || touched.has(field) ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || !valid || !changed) return;
		saving = true;
		error = '';
		const failure = await save(
			{
				...inputOf(current),
				domainController: form.domainController.trim(),
				site: form.site.trim()
			},
			host
		);
		if (closed) return;
		saving = false;
		if (failure) {
			error = failure;
			return;
		}
		toast.success('Saved the domain controller settings', { position: 'bottom-center' });
		onSaved();
		onClose();
	}
</script>

{#snippet text(field: Field, label: string, help: string)}
	<FieldBlock id="{id}-{field}" {label} {help} error={problem(field)}>
		<Input
			id="{id}-{field}"
			bind:value={form[field]}
			placeholder="Automatic"
			autocomplete="off"
			spellcheck="false"
			class="font-mono placeholder:font-sans"
			disabled={saving}
			onblur={() => touched.add(field)}
			aria-invalid={problem(field) ? true : undefined}
		/>
	</FieldBlock>
{/snippet}

<EditDialog
	title="Edit Domain Controller"
	icon="icon-[lucide--server]"
	description="Which domain controller this node talks to."
	{saving}
	changed={changed && !(attempted && !valid)}
	{error}
	onSubmit={() => void submit()}
	{onClose}
>
	<div class="grid gap-4 sm:grid-cols-2">
		{@render text(
			'domainController',
			'Preferred Controller',
			'A domain controller to use first, like dc1.ad.example.com. Leave it empty to find one through DNS.'
		)}
		{@render text(
			'site',
			'AD Site',
			'The Active Directory site this node is in, to prefer controllers nearby. Leave it empty to work it out automatically.'
		)}
	</div>
	{#if current.joined}
		<p class="text-muted-foreground text-xs leading-5">
			Saving applies the change to the running domain membership.
		</p>
	{/if}
</EditDialog>
