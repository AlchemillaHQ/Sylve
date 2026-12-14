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
	import { toast } from 'svelte-sonner';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { inputOf, ouProblem, save } from './ad';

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

	const id = $props.id();
	const host = untrack(() => hostname);
	const current = untrack(() => ad);
	let closed = false;

	let form = $state({
		short: current.useDefaultDomain,
		cache: !current.disableCache,
		dns: !current.skipDNSRegistration,
		ou: current.computerOU
	});
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');

	let issue = $derived(ouProblem(form.ou));
	let changed = $derived(
		form.short !== current.useDefaultDomain ||
			form.cache === current.disableCache ||
			form.dns === current.skipDNSRegistration ||
			form.ou.trim() !== current.computerOU
	);

	onDestroy(() => (closed = true));

	function problem(): string {
		if (typing(`${id}-ou`)) return '';
		return attempted || touched ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || issue || !changed) return;
		saving = true;
		error = '';
		const failure = await save(
			{
				...inputOf(current),
				useDefaultDomain: form.short,
				disableCache: !form.cache,
				skipDNSRegistration: !form.dns,
				computerOU: form.ou.trim()
			},
			host
		);
		if (closed) return;
		saving = false;
		if (failure) {
			error = failure;
			return;
		}
		toast.success('Saved the Active Directory options', { position: 'bottom-center' });
		onSaved();
		onClose();
	}
</script>

<EditDialog
	title="Edit Options"
	icon="icon-[lucide--sliders-horizontal]"
	description="How domain accounts appear on this node, and how it joins."
	{saving}
	changed={changed && !(attempted && Boolean(issue))}
	{error}
	onSubmit={() => void submit()}
	{onClose}
>
	<Toggle
		id="{id}-short"
		label="Short Usernames"
		help="Show and accept domain accounts as alice instead of DOMAIN\alice. Accounts from trusted domains still need their domain."
		checked={form.short}
		disabled={saving}
		onChange={(value) => (form.short = value)}
	/>
	<Toggle
		id="{id}-cache"
		label="Cache Directory Lookups"
		help="Remember account and group lookups for five minutes. Turn it off if accounts and group memberships change often, at the cost of slower lookups."
		checked={form.cache}
		disabled={saving}
		onChange={(value) => (form.cache = value)}
	/>
	<Toggle
		id="{id}-dns"
		label="Register in the Domain’s DNS"
		help="When joining, add this node’s name to the domain’s DNS. Turn it off to manage its DNS record yourself."
		checked={form.dns}
		disabled={saving}
		onChange={(value) => (form.dns = value)}
	/>
	<FieldBlock
		id="{id}-ou"
		label="Computer Account OU"
		help="Where the domain creates this node’s computer account when it joins, as a path like Computers/Servers. Leave it empty for the domain’s default."
		error={problem()}
	>
		<Input
			id="{id}-ou"
			bind:value={form.ou}
			placeholder="Default"
			autocomplete="off"
			spellcheck="false"
			class="font-mono placeholder:font-sans"
			disabled={saving}
			onblur={() => (touched = true)}
			aria-invalid={problem() ? true : undefined}
		/>
	</FieldBlock>
	{#if current.joined}
		<p class="text-muted-foreground text-xs leading-5">
			The DNS and OU settings only matter when joining, so they apply next time this node joins.
		</p>
	{/if}
</EditDialog>
