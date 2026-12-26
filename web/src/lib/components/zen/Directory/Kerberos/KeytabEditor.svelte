<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { saveKerberosKeytab } from '$lib/api/directory-services';
	import { Input } from '$lib/components/ui/input/index.js';
	import type { ActiveDirectory, KerberosKeytab } from '$lib/types/directory-services';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { errorOf } from '../ActiveDirectory/ad';
	import {
		encode,
		KEYTAB_LIMIT,
		keytabFileProblem,
		keytabNameProblem,
		nfsNeeds,
		rawError,
		readable
	} from './kerberos';

	let {
		hostname,
		keytabs,
		keytab = null,
		ad,
		nfsPrincipal = '',
		onClose,
		onSaved
	}: {
		hostname: string;
		keytabs: KerberosKeytab[];
		keytab?: KerberosKeytab | null;
		ad: ActiveDirectory | null;
		nfsPrincipal?: string;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	type Field = 'name' | 'file';
	type Chosen = { name: string; size: number; data: Uint8Array | null };

	const id = $props.id();
	const host = untrack(() => hostname);
	const existing = untrack(() => keytab);
	const signIn =
		existing && untrack(() => ad?.keytabId === existing.id)
			? untrack(() => ad?.kerberosPrincipal ?? '')
			: '';
	const nfs =
		existing && untrack(() => nfsNeeds(existing, keytabs, nfsPrincipal))
			? untrack(() => nfsPrincipal)
			: '';

	let name = $state(existing?.name ?? '');
	let file = $state<Chosen | null>(null);
	let reading = $state(false);
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');
	let serverErrors = $state<Partial<Record<Field, { message: string; value: string }>>>({});
	let closed = false;

	let issues = $derived.by(() => {
		const found: Partial<Record<Field, string>> = {};
		const nameIssue = keytabNameProblem(name, keytabs, existing?.id ?? null);
		if (nameIssue) found.name = nameIssue;
		if (file) {
			const fileIssue = file.data ? keytabFileProblem(file.data) : 'Up to 1 MiB';
			if (fileIssue) found.file = fileIssue;
		} else if (!existing) {
			found.file = 'Required';
		}
		return found;
	});
	let valid = $derived(Object.keys(issues).length === 0);
	let snapshot = $derived(`${name}\n${file?.name ?? ''}\n${file?.size ?? ''}`);

	onDestroy(() => (closed = true));

	function problem(field: Field): string {
		const server = serverErrors[field];
		if (server && server.value === snapshot) return server.message;
		const issue = issues[field] ?? '';
		if (field === 'name' && typing(`${id}-name`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	async function choose(picked: File | undefined) {
		if (!picked) return;
		touched.add('file');
		if (picked.size > KEYTAB_LIMIT) {
			file = { name: picked.name, size: picked.size, data: null };
			return;
		}
		reading = true;
		try {
			const data = new Uint8Array(await picked.arrayBuffer());
			if (!closed) file = { name: picked.name, size: picked.size, data };
		} catch {
			if (!closed) error = 'The file couldn’t be read.';
		} finally {
			if (!closed) reading = false;
		}
	}

	function placeError(raw: string): boolean {
		const field = (target: Field, message: string) => {
			serverErrors[target] = { message, value: snapshot };
			return true;
		};
		switch (raw) {
			case 'invalid or reserved keytab name':
				return field('name', 'Not allowed');
			case 'name already exists':
				return field('name', 'There’s already a keytab by this name');
			case 'a keytab file is required':
				return field('file', 'Required');
			case 'expected a version-2 Kerberos keytab (maximum 1 MiB)':
				return field('file', 'Not a keytab file');
			case 'keytab contains no principals':
				return field('file', 'It has no principals');
			case "replacement removes AD's selected principal":
				return field('file', signIn ? `It must include ${signIn}` : 'It’s missing a principal');
			case 'replacement removes the NFS service principal':
				return field('file', nfs ? `It must include ${nfs}` : 'It’s missing a principal');
			case 'an upload cannot replace managed machine principals':
				return field('file', 'It holds this node’s machine account keys');
			case 'truncated keytab entry':
			case 'invalid keytab principal':
			case 'unsupported keytab principal characters':
			case 'invalid keytab principal component':
			case 'invalid keytab key entry':
				return field('file', 'The file is damaged or unsupported');
		}
		return false;
	}

	async function save() {
		attempted = true;
		if (saving || reading || !valid) return;
		saving = true;
		error = '';
		const label = name.trim();
		try {
			const result = await saveKerberosKeytab(
				existing?.id ?? null,
				label,
				file?.data ? encode(file.data) : '',
				{ hostname: host }
			);
			if (closed) return;
			if (result.status === 'error') {
				if (!placeError(rawError(result))) error = readable(result);
				return;
			}
			toast.success(existing ? `Saved the ${label} keytab` : `Added the ${label} keytab`, {
				position: 'bottom-center'
			});
			onSaved();
			onClose();
		} catch (cause) {
			if (!closed) error = errorOf(cause);
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title={existing ? `Edit ${existing.name}` : 'New Keytab'}
	icon="icon-[mdi--key-chain]"
	description={existing
		? 'Rename it or replace its file. Sylve never shows the keys inside.'
		: 'Let this node sign in as the principals in a keytab. Sylve encrypts it and never shows the keys inside.'}
	{saving}
	changed={!(attempted && !valid)}
	{error}
	action={existing ? 'Save Changes' : 'Add Keytab'}
	busy="Saving…"
	onSubmit={() => void save()}
	{onClose}
>
	<FieldBlock id="{id}-name" label="Name" error={problem('name')}>
		<Input
			id="{id}-name"
			bind:value={name}
			placeholder="Name"
			autocomplete="off"
			spellcheck="false"
			maxlength={120}
			disabled={saving}
			onblur={() => touched.add('name')}
			aria-invalid={problem('name') ? true : undefined}
		/>
	</FieldBlock>
	<FieldBlock
		id="{id}-file"
		label="Keytab File"
		help={signIn
			? `Active Directory signs in as ${signIn}, so a new file must include it. Up to 1 MiB.`
			: nfs
				? `NFS uses ${nfs}, so a new file must include it. Up to 1 MiB.`
				: 'A Kerberos keytab, up to 1 MiB.'}
		error={problem('file')}
	>
		<div class="flex min-w-0 items-center gap-3">
			<label
				class="border-input hover:bg-accent hover:text-accent-foreground inline-flex h-9 shrink-0 cursor-pointer items-center gap-2 rounded-md border px-3 text-sm font-medium shadow-xs {saving ||
				reading
					? 'pointer-events-none opacity-50'
					: ''}"
			>
				<span class="icon-[lucide--file-up] size-4" aria-hidden="true"></span>
				Choose File…
				<input
					id="{id}-file"
					type="file"
					class="sr-only"
					disabled={saving || reading}
					aria-invalid={problem('file') ? true : undefined}
					onchange={(event) => {
						void choose(event.currentTarget.files?.[0]);
						event.currentTarget.value = '';
					}}
				/>
			</label>
			<span class="min-w-0 truncate text-sm {file ? '' : 'text-muted-foreground'}">
				{#if file}
					{file.name} · {formatBytesBinary(file.size)}
				{:else if existing}
					Unchanged · {existing.principals.length}
					{existing.principals.length === 1 ? 'principal' : 'principals'}
				{:else}
					No file chosen
				{/if}
			</span>
		</div>
	</FieldBlock>
</EditDialog>
