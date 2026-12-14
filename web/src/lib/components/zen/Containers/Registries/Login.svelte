<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { saveRegistryCredential } from '$lib/api/container/resources';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import type { RegistryCredential } from '$lib/types/container/container';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { hostOf, problems, serverProblem, type Field, type Form } from './registries';

	let {
		hostname,
		logins,
		login = null,
		onClose,
		onSaved
	}: {
		hostname: string;
		logins: RegistryCredential[];
		login?: RegistryCredential | null;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const host = untrack(() => hostname);
	const existing = untrack(() => login);
	const editing = existing !== null;

	let form = $state<Form>({
		registry: existing?.registry ?? '',
		username: existing?.username ?? '',
		password: ''
	});
	const touched = new SvelteSet<Field>();
	let revealed = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');
	let detail = $state('');
	let unchecked = $state('');
	let serverErrors = $state<Partial<Record<Field, { message: string; value: string }>>>({});
	let closed = false;

	let issues = $derived(problems(form, logins, editing));
	let valid = $derived(Object.keys(issues).length === 0);
	let snapshot = $derived(JSON.stringify(form));
	let skipCheck = $derived(unchecked !== '' && unchecked === snapshot);

	onDestroy(() => (closed = true));

	function problem(field: Field): string {
		const server = serverErrors[field];
		if (server && server.value === snapshot) return server.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	async function save() {
		attempted = true;
		if (saving || !valid) return;
		saving = true;
		error = '';
		detail = '';
		const registry = hostOf(form.registry);
		try {
			const result = await saveRegistryCredential(
				{
					registry,
					username: form.username.trim(),
					password: form.password,
					check: !skipCheck
				},
				host
			);
			if (closed) return;
			if (isAPIResponse(result)) {
				const found = serverProblem(result, registry);
				if (found.kind === 'field') {
					serverErrors[found.field] = { message: found.message, value: snapshot };
					return;
				}
				error = found.message;
				detail = found.detail;
				unchecked = found.kind === 'unchecked' ? snapshot : '';
				return;
			}
			toast.success(
				skipCheck
					? `Saved the login for ${registry} without checking it`
					: `Saved the login for ${registry}`,
				{
					position: 'bottom-center'
				}
			);
			onSaved();
			onClose();
		} catch {
			if (!closed) error = 'The login couldn’t be saved.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title={editing ? `Edit Login for ${existing?.registry}` : 'New Registry Login'}
	icon="icon-[lucide--key-round]"
	description="Let containers pull private images from a registry."
	{saving}
	changed={!(attempted && !valid)}
	{error}
	{detail}
	action={skipCheck ? 'Save Anyway' : 'Save Login'}
	busy={skipCheck ? 'Saving…' : 'Checking…'}
	onSubmit={() => void save()}
	{onClose}
>
	<FieldBlock
		id="{id}-registry"
		label="Registry"
		help="The registry’s host name, such as ghcr.io, quay.io or docker.io for Docker Hub. Add the port if it has one, like registry.local:5000."
		error={problem('registry')}
	>
		<Input
			id="{id}-registry"
			bind:value={form.registry}
			placeholder="Registry"
			autocomplete="off"
			spellcheck="false"
			class="font-mono placeholder:font-sans"
			disabled={saving || editing}
			onblur={() => touched.add('registry')}
			aria-invalid={problem('registry') ? true : undefined}
		/>
	</FieldBlock>
	<FieldBlock
		id="{id}-username"
		label="Username"
		help="Your account on the registry."
		error={problem('username')}
	>
		<Input
			id="{id}-username"
			bind:value={form.username}
			placeholder="Username"
			autocomplete="username"
			spellcheck="false"
			disabled={saving}
			onblur={() => touched.add('username')}
			aria-invalid={problem('username') ? true : undefined}
		/>
	</FieldBlock>
	<FieldBlock
		id="{id}-password"
		label="Password"
		help={editing
			? 'Sylve doesn’t show saved passwords, so enter it again. Most registries take an access token here; GitHub needs a token with read:packages.'
			: 'Most registries take an access token here; GitHub needs a token with read:packages.'}
		error={problem('password')}
	>
		<div class="flex items-center gap-2">
			<Input
				id="{id}-password"
				type={revealed ? 'text' : 'password'}
				bind:value={form.password}
				placeholder="Password or Token"
				autocomplete="new-password"
				spellcheck="false"
				class="min-w-0 flex-1"
				disabled={saving}
				onblur={() => touched.add('password')}
				aria-invalid={problem('password') ? true : undefined}
			/>
			<Button
				type="button"
				variant="outline"
				size="icon"
				class="size-9 shrink-0"
				disabled={saving}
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
	{#if skipCheck}
		<p class="text-muted-foreground text-xs leading-5">
			Save Anyway stores the login without checking it. A wrong password shows up when a pull fails.
		</p>
	{/if}
</EditDialog>
