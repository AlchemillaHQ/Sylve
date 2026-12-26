<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { discoverActiveDirectory } from '$lib/api/directory-services';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { ActiveDirectory, KerberosRealm } from '$lib/types/directory-services';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { domainProblem, errorOf, inputOf, netbiosProblem, save } from './ad';

	let {
		hostname,
		ad,
		realms,
		onClose,
		onSaved
	}: {
		hostname: string;
		ad: ActiveDirectory;
		realms: KerberosRealm[];
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	type Field = 'domain' | 'workgroup' | 'computerName';

	const id = $props.id();
	const host = untrack(() => hostname);
	const current = untrack(() => ad);
	const locked = current.sharePrincipalsInUse;
	const lockReason = 'Remove domain accounts from share permissions to change it';
	const lifetime = new AbortController();

	let form = $state({
		domain: current.domain,
		workgroup: current.workgroup,
		computerName: current.computerName,
		realm: String(current.realmId || '')
	});
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let discovering = $state(false);
	let discovered = $state('');
	let error = $state('');

	let domain = $derived(form.domain.trim().toUpperCase());
	let matching = $derived(realms.filter((realm) => realm.realm === domain));
	let issues = $derived<Partial<Record<Field, string>>>(
		Object.fromEntries(
			[
				['domain', domainProblem(form.domain)],
				['workgroup', netbiosProblem(form.workgroup, false)],
				['computerName', netbiosProblem(form.computerName, true)]
			].filter(([, issue]) => issue)
		)
	);
	let valid = $derived(Object.keys(issues).length === 0);
	let forgets = $derived(
		current.joinPasswordConfigured && Boolean(current.domain) && domain !== current.domain
	);
	let changed = $derived(
		domain !== current.domain ||
			form.workgroup.trim().toUpperCase() !== current.workgroup ||
			form.computerName.trim().toUpperCase() !== current.computerName ||
			Number(form.realm || 0) !== current.realmId
	);

	$effect(() => {
		if (form.realm && !matching.some((realm) => String(realm.id) === form.realm)) {
			untrack(() => (form.realm = ''));
		}
	});

	onDestroy(() => lifetime.abort());

	function problem(field: Field): string {
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	async function discover() {
		touched.add('domain');
		if (discovering || saving || domainProblem(form.domain)) return;
		const input = {
			domain: form.domain.trim(),
			site: current.site,
			domainController: current.domainController
		};
		discovering = true;
		discovered = '';
		error = '';
		try {
			const result = await discoverActiveDirectory(input, { hostname: host });
			if (lifetime.signal.aborted || input.domain !== form.domain.trim()) return;
			if (!form.workgroup.trim()) form.workgroup = result.workgroup;
			discovered = [
				`Found ${result.workgroup}${result.site ? ` in site ${result.site}` : ''} through ${result.domainController}.`,
				form.workgroup.trim().toUpperCase() !== result.workgroup
					? `The workgroup above doesn’t match the domain’s ${result.workgroup}.`
					: '',
				result.warning
			]
				.filter(Boolean)
				.join(' ');
		} catch (cause) {
			if (!lifetime.signal.aborted) error = errorOf(cause);
		} finally {
			if (!lifetime.signal.aborted) discovering = false;
		}
	}

	async function submit() {
		attempted = true;
		if (saving || !valid || !changed) return;
		saving = true;
		error = '';
		const failure = await save(
			{
				...inputOf(current),
				domain: form.domain.trim(),
				workgroup: form.workgroup.trim(),
				computerName: form.computerName.trim(),
				realmId: Number(form.realm || 0),
				...(forgets ? { joinUsername: current.joinUsername, clearJoinPassword: true } : {})
			},
			host
		);
		if (lifetime.signal.aborted) return;
		saving = false;
		if (failure) {
			error = failure;
			return;
		}
		toast.success('Saved the domain settings', { position: 'bottom-center' });
		onSaved();
		onClose();
	}
</script>

<EditDialog
	title="Edit Domain"
	icon="icon-[carbon--directory-domain]"
	description="The domain this node joins and the name it joins as."
	saving={saving || discovering}
	changed={changed && !(attempted && !valid)}
	{error}
	busy={discovering ? 'Discovering…' : 'Saving…'}
	onSubmit={() => void submit()}
	{onClose}
>
	<div class="grid gap-4 sm:grid-cols-2">
		<FieldBlock
			id="{id}-domain"
			label="Domain"
			help="The Active Directory domain’s DNS name, like ad.example.com."
			error={problem('domain')}
			class="sm:col-span-2"
		>
			{#snippet extra()}
				<Button
					type="button"
					variant="outline"
					size="sm"
					class="h-7 gap-1.5 text-xs"
					disabled={saving || discovering || locked}
					title={locked ? lockReason : undefined}
					onclick={() => void discover()}
				>
					<span
						class="{discovering
							? 'icon-[lucide--loader-circle] animate-spin'
							: 'icon-[lucide--search]'} size-3.5"
						aria-hidden="true"
					></span>
					{discovering ? 'Discovering…' : 'Discover'}
				</Button>
			{/snippet}
			<Input
				id="{id}-domain"
				bind:value={form.domain}
				placeholder="Domain"
				autocomplete="off"
				spellcheck="false"
				class="font-mono placeholder:font-sans"
				disabled={saving || discovering || locked}
				title={locked ? lockReason : undefined}
				onblur={() => touched.add('domain')}
				aria-invalid={problem('domain') ? true : undefined}
			/>
			{#if discovered}
				<p class="text-muted-foreground text-xs leading-5" role="status">{discovered}</p>
			{/if}
		</FieldBlock>
		<FieldBlock
			id="{id}-workgroup"
			label="Workgroup"
			help="The domain’s NetBIOS name, up to 15 characters. Leave it empty and Sylve finds it when you save, or use Discover."
			error={problem('workgroup')}
		>
			<Input
				id="{id}-workgroup"
				bind:value={form.workgroup}
				placeholder="Automatic"
				autocomplete="off"
				spellcheck="false"
				class="font-mono uppercase placeholder:font-sans placeholder:normal-case"
				disabled={saving || discovering || locked}
				title={locked ? lockReason : undefined}
				onblur={() => touched.add('workgroup')}
				aria-invalid={problem('workgroup') ? true : undefined}
			/>
		</FieldBlock>
		<FieldBlock
			id="{id}-computerName"
			label="Computer Name"
			help="The name this node joins the domain as. Up to 15 characters, unique in the domain."
			error={problem('computerName')}
		>
			<Input
				id="{id}-computerName"
				bind:value={form.computerName}
				placeholder="Computer Name"
				autocomplete="off"
				spellcheck="false"
				class="font-mono uppercase placeholder:font-sans placeholder:normal-case"
				disabled={saving || discovering}
				onblur={() => touched.add('computerName')}
				aria-invalid={problem('computerName') ? true : undefined}
			/>
		</FieldBlock>
		<FieldBlock
			id="{id}-realm"
			label="Kerberos Realm"
			help="Leave it on Automatic to find the domain’s Kerberos servers through DNS. Pick a realm from Kerberos › Realms to name them yourself; it must match the domain."
			class="sm:col-span-2"
		>
			<Select.Root
				type="single"
				value={form.realm}
				disabled={saving || discovering}
				onValueChange={(value) => (form.realm = value)}
			>
				<Select.Trigger id="{id}-realm" class="bg-background h-9 w-full dark:hover:bg-input/30">
					<span class="truncate">
						{realms.find((realm) => String(realm.id) === form.realm)?.realm ?? 'Automatic'}
					</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					<Select.Item value="" label="Automatic">Automatic</Select.Item>
					{#each realms as realm (realm.id)}
						<Select.Item
							value={String(realm.id)}
							label={realm.realm}
							disabled={realm.realm !== domain}
						>
							<span class="font-mono">{realm.realm}</span>
							{#if realm.realm !== domain}
								<span class="text-muted-foreground ml-auto text-xs">Not This Domain</span>
							{/if}
						</Select.Item>
					{/each}
				</Select.Content>
			</Select.Root>
		</FieldBlock>
	</div>
	{#if locked}
		<p class="text-muted-foreground text-xs leading-5">
			Shares give domain accounts access, so the domain and workgroup can’t change until those
			accounts are removed from share permissions.
		</p>
	{/if}
	{#if forgets}
		<p class="text-muted-foreground text-xs leading-5">
			The saved join password is for {current.domain}, so Sylve forgets it. Add one for the new
			domain under Join Sign-In.
		</p>
	{/if}
</EditDialog>
