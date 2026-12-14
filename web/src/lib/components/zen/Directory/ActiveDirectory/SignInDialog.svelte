<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { ActiveDirectory, KerberosKeytab } from '$lib/types/directory-services';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import Segmented from '../../Containers/Spec/Segmented.svelte';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { inputOf, save, usernameProblem } from './ad';

	let {
		hostname,
		ad,
		keytabs,
		onClose,
		onSaved
	}: {
		hostname: string;
		ad: ActiveDirectory;
		keytabs: KerberosKeytab[];
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	type Field = 'keytab' | 'principal' | 'username' | 'password';

	const id = $props.id();
	const host = untrack(() => hostname);
	const current = untrack(() => ad);
	const uploaded = untrack(() => keytabs.filter((keytab) => !keytab.managed));
	let closed = false;

	let method = $state<'keytab' | 'password'>(current.keytabId ? 'keytab' : 'password');
	let keytab = $state(current.keytabId ? String(current.keytabId) : '');
	let principal = $state(current.kerberosPrincipal);
	let username = $state(current.keytabId ? '' : current.joinUsername);
	let password = $state('');
	let forget = $state(false);
	let revealed = $state(false);
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');

	let principals = $derived(
		uploaded.find((entry) => String(entry.id) === keytab)?.principals ?? []
	);
	let keeps = $derived(
		current.joinPasswordConfigured && !current.keytabId && username.trim() === current.joinUsername
	);
	let issues = $derived.by(() => {
		const result: Partial<Record<Field, string>> = {};
		if (method === 'keytab') {
			if (!keytab) result.keytab = 'Required';
			if (!principal || !principals.includes(principal)) result.principal = 'Required';
			return result;
		}
		const name = username.trim();
		if (name) {
			const issue = usernameProblem(name);
			if (issue) result.username = issue;
			else if (!password && !forget && !keeps) result.password = 'Required';
		} else if (password) {
			result.username = 'Required';
		}
		return result;
	});
	let valid = $derived(Object.keys(issues).length === 0);
	let changed = $derived(
		method === 'keytab'
			? Number(keytab) !== current.keytabId || principal !== current.kerberosPrincipal
			: Boolean(current.keytabId) ||
					username.trim() !== current.joinUsername ||
					Boolean(password) ||
					forget
	);

	onDestroy(() => {
		closed = true;
		password = '';
	});

	function problem(field: Field): string {
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	function chooseKeytab(value: string) {
		keytab = value;
		const list = uploaded.find((entry) => String(entry.id) === value)?.principals ?? [];
		principal = list.length === 1 ? list[0] : '';
	}

	async function submit() {
		attempted = true;
		if (saving || !valid || !changed) return;
		saving = true;
		error = '';
		const failure = await save(
			method === 'keytab'
				? {
						...inputOf(current),
						keytabId: Number(keytab),
						kerberosPrincipal: principal,
						joinUsername: ''
					}
				: {
						...inputOf(current),
						keytabId: 0,
						kerberosPrincipal: '',
						joinUsername: username.trim(),
						...(password ? { joinPassword: password } : {}),
						...(forget && !password ? { clearJoinPassword: true } : {})
					},
			host
		);
		if (closed) return;
		saving = false;
		if (failure) {
			error = failure;
			return;
		}
		password = '';
		toast.success('Saved the join sign-in', { position: 'bottom-center' });
		onSaved();
		onClose();
	}
</script>

<EditDialog
	title="Edit Join Sign-In"
	icon="icon-[lucide--key-round]"
	description="How this node signs in to the domain when it joins."
	{saving}
	changed={changed && !(attempted && !valid)}
	{error}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-method"
		label="Sign In With"
		help="A keytab holds a domain account’s keys, so joining needs no password. With a password, Sylve can save it encrypted or ask for it each time you join."
		labelFor={false}
	>
		<Segmented
			label="Sign In With"
			options={[
				{ value: 'keytab', label: 'Keytab' },
				{ value: 'password', label: 'Password' }
			]}
			value={method}
			disabled={saving}
			onChange={(value) => (method = value as 'keytab' | 'password')}
		/>
	</FieldBlock>

	{#if method === 'keytab'}
		<div class="grid gap-4 sm:grid-cols-2">
			<FieldBlock
				id="{id}-keytab"
				label="Keytab"
				help="A keytab uploaded under Directory Services › Kerberos › Keytabs."
				error={problem('keytab')}
			>
				<Select.Root type="single" value={keytab} disabled={saving} onValueChange={chooseKeytab}>
					<Select.Trigger
						id="{id}-keytab"
						class="bg-background h-9 w-full dark:hover:bg-input/30"
						aria-invalid={problem('keytab') ? true : undefined}
					>
						<span class="truncate {keytab ? '' : 'text-muted-foreground'}">
							{uploaded.find((entry) => String(entry.id) === keytab)?.name ?? 'Choose a Keytab'}
						</span>
					</Select.Trigger>
					<Select.Content class="z-60">
						{#each uploaded as entry (entry.id)}
							<Select.Item value={String(entry.id)} label={entry.name}>{entry.name}</Select.Item>
						{:else}
							<p class="text-muted-foreground px-2 py-1.5 text-sm">
								No keytabs yet. Upload one under Kerberos › Keytabs.
							</p>
						{/each}
					</Select.Content>
				</Select.Root>
			</FieldBlock>
			<FieldBlock
				id="{id}-principal"
				label="Principal"
				help="The account in the keytab that joins the domain."
				error={problem('principal')}
			>
				<Select.Root
					type="single"
					value={principal}
					disabled={saving || !keytab}
					onValueChange={(value) => (principal = value)}
				>
					<Select.Trigger
						id="{id}-principal"
						class="bg-background h-9 w-full font-mono dark:hover:bg-input/30"
						aria-invalid={problem('principal') ? true : undefined}
					>
						<span class="truncate {principal ? '' : 'text-muted-foreground font-sans'}">
							{principal || 'Choose a Principal'}
						</span>
					</Select.Trigger>
					<Select.Content class="z-60">
						{#each principals as entry (entry)}
							<Select.Item value={entry} label={entry}>
								<span class="font-mono">{entry}</span>
							</Select.Item>
						{/each}
					</Select.Content>
				</Select.Root>
			</FieldBlock>
		</div>
		{#if current.joinPasswordConfigured}
			<p class="text-muted-foreground text-xs leading-5">
				Switching to a keytab forgets the saved password for {current.joinUsername}.
			</p>
		{/if}
	{:else}
		<div class="grid gap-4 sm:grid-cols-2">
			<FieldBlock
				id="{id}-username"
				label="Username"
				help="A domain account allowed to join computers, like joinuser or joinuser@AD.EXAMPLE.COM. Leave it empty to enter it each time you join."
				error={problem('username')}
			>
				<Input
					id="{id}-username"
					bind:value={username}
					placeholder="Optional"
					autocomplete="off"
					spellcheck="false"
					disabled={saving}
					onblur={() => touched.add('username')}
					aria-invalid={problem('username') ? true : undefined}
				/>
			</FieldBlock>
			<FieldBlock
				id="{id}-password"
				label="Password"
				help={keeps
					? 'Sylve doesn’t show the saved password. Leave it empty to keep it.'
					: 'Saved encrypted on this node and used when you join.'}
				error={problem('password')}
			>
				<div class="flex items-center gap-2">
					<Input
						id="{id}-password"
						type={revealed ? 'text' : 'password'}
						bind:value={password}
						placeholder={keeps ? 'Unchanged' : 'Password'}
						autocomplete="new-password"
						spellcheck="false"
						class="min-w-0 flex-1"
						disabled={saving || forget}
						onblur={() => touched.add('password')}
						aria-invalid={problem('password') ? true : undefined}
					/>
					<Button
						type="button"
						variant="outline"
						size="icon"
						class="size-9 shrink-0"
						disabled={saving || forget}
						onclick={() => (revealed = !revealed)}
						aria-label={revealed ? 'Hide password' : 'Show password'}
						aria-pressed={revealed}
					>
						<span
							class="{revealed ? 'icon-[lucide--eye-off]' : 'icon-[lucide--eye]'} size-4"
							aria-hidden="true"
						></span>
					</Button>
				</div>
			</FieldBlock>
		</div>
		{#if current.joinPasswordConfigured && !current.keytabId}
			<Toggle
				id="{id}-forget"
				label="Forget the Saved Password"
				help="Remove the saved password. You’ll enter it when you join."
				checked={forget}
				disabled={saving || Boolean(password)}
				onChange={(value) => (forget = value)}
			/>
		{/if}
	{/if}
</EditDialog>
