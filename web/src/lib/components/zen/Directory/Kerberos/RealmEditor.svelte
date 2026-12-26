<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { discoverKerberosRealm, saveKerberosRealm } from '$lib/api/directory-services';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { ActiveDirectory, KerberosRealm } from '$lib/types/directory-services';
	import { APIRequestError } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { errorOf } from '../ActiveDirectory/ad';
	import { lines, rawError, readable, realmProblem, realmUse, serversProblem } from './kerberos';

	let {
		hostname,
		realms,
		realm = null,
		ad,
		onClose,
		onSaved
	}: {
		hostname: string;
		realms: KerberosRealm[];
		realm?: KerberosRealm | null;
		ad: ActiveDirectory | null;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	type Field = 'realm' | 'kdc' | 'kpasswd' | 'admin';
	type Lists = Exclude<Field, 'realm'>;

	const id = $props.id();
	const host = untrack(() => hostname);
	const existing = untrack(() => realm);
	const locked =
		existing && untrack(() => realmUse(existing, ad))
			? 'Active Directory uses this realm, so its name can’t change'
			: '';
	const LISTS: { field: Lists; label: string; help: string }[] = [
		{
			field: 'kdc',
			label: 'KDCs',
			help: 'The servers that hand out tickets, one per line. Add :port for a non-standard port.'
		},
		{
			field: 'kpasswd',
			label: 'Password Servers',
			help: 'The servers that change passwords, one per line.'
		},
		{
			field: 'admin',
			label: 'Admin Servers',
			help: 'The kadmin servers, one per line. Active Directory doesn’t have one.'
		}
	];

	let form = $state<Record<Field, string>>({
		realm: existing?.realm ?? '',
		kdc: existing?.kdc.join('\n') ?? '',
		kpasswd: existing?.kpasswdServer.join('\n') ?? '',
		admin: existing?.adminServer.join('\n') ?? ''
	});
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let discovering = $state(false);
	let error = $state('');
	let serverErrors = $state<Partial<Record<Field, { message: string; value: string }>>>({});
	let closed = false;

	let issues = $derived.by(() => {
		const found: Partial<Record<Field, string>> = {};
		const name = realmProblem(form.realm, realms, existing?.id ?? null);
		if (name) found.realm = name;
		for (const { field } of LISTS) {
			const servers = serversProblem(form[field]);
			if (servers) found[field] = servers;
		}
		return found;
	});
	let valid = $derived(Object.keys(issues).length === 0);
	let snapshot = $derived(JSON.stringify(form));
	let discoverBlock = $derived(
		discovering
			? 'Discovering…'
			: !form.realm.trim()
				? 'Enter the realm first'
				: issues.realm && issues.realm !== 'There’s already a realm by this name'
					? 'Enter a valid realm first'
					: ''
	);

	onDestroy(() => (closed = true));

	function problem(field: Field): string {
		const server = serverErrors[field];
		if (server && server.value === snapshot) return server.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	async function discover() {
		if (discoverBlock) return;
		discovering = true;
		error = '';
		try {
			const found = await discoverKerberosRealm(form.realm.trim().toUpperCase(), {
				hostname: host
			});
			if (closed) return;
			form.kdc = found.kdc.join('\n');
			if (found.kpasswdServer.length) form.kpasswd = found.kpasswdServer.join('\n');
			if (found.adminServer.length) form.admin = found.adminServer.join('\n');
		} catch (cause) {
			if (closed) return;
			const raw = cause instanceof APIRequestError ? rawError(cause.response) : '';
			if (/discovery failed|no usable Kerberos servers/.test(raw)) {
				serverErrors.realm = { message: 'No Kerberos servers found in DNS', value: snapshot };
			} else if (raw === 'invalid Kerberos realm name') {
				serverErrors.realm = { message: 'Not a valid realm name', value: snapshot };
			} else {
				error = errorOf(cause);
			}
		} finally {
			if (!closed) discovering = false;
		}
	}

	function placeError(raw: string): boolean {
		const field = (target: Field, message: string) => {
			serverErrors[target] = { message, value: snapshot };
			return true;
		};
		if (raw === 'invalid Kerberos realm name') return field('realm', 'Not a valid realm name');
		if (raw === 'name already exists')
			return field('realm', 'There’s already a realm by this name');
		if (raw === 'AD references this realm')
			return field('realm', 'Active Directory uses this realm');
		const bad = /^invalid Kerberos server: (.*)$/.exec(raw)?.[1].trim();
		if (bad !== undefined) {
			const list = LISTS.find(({ field: name }) => lines(form[name]).includes(bad));
			if (list) return field(list.field, `${bad} isn’t a valid server`);
		}
		return false;
	}

	async function save() {
		attempted = true;
		if (saving || discovering || !valid) return;
		saving = true;
		error = '';
		const name = form.realm.trim().toUpperCase();
		try {
			const result = await saveKerberosRealm(
				existing?.id ?? null,
				{
					realm: name,
					kdc: lines(form.kdc),
					kpasswdServer: lines(form.kpasswd),
					adminServer: lines(form.admin)
				},
				{ hostname: host }
			);
			if (closed) return;
			if (result.status === 'error') {
				if (!placeError(rawError(result))) error = readable(result);
				return;
			}
			toast.success(existing ? `Saved the ${name} realm` : `Added the ${name} realm`, {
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
	title={existing ? `Edit ${existing.realm}` : 'New Realm'}
	icon="icon-[mdi--earth]"
	description="Tell Kerberos where a realm’s servers are. Leave a list empty to find them through DNS."
	saving={saving || discovering}
	changed={!(attempted && !valid)}
	{error}
	action={existing ? 'Save Changes' : 'Add Realm'}
	busy="Saving…"
	onSubmit={() => void save()}
	{onClose}
>
	<FieldBlock
		id="{id}-realm"
		label="Realm"
		help="The realm’s name, usually the Active Directory domain in capitals."
		error={problem('realm')}
	>
		<div class="flex items-center gap-2">
			{#if locked}
				<Tooltip.Root delayDuration={300}>
					<Tooltip.Trigger>
						{#snippet child({ props })}
							<span {...props} class="block min-w-0 flex-1">
								<Input
									id="{id}-realm"
									value={form.realm}
									readonly
									aria-disabled="true"
									class="cursor-help font-mono opacity-50"
								/>
							</span>
						{/snippet}
					</Tooltip.Trigger>
					<Tooltip.Content side="bottom" sideOffset={6} class="max-w-72 text-left">
						{locked}
					</Tooltip.Content>
				</Tooltip.Root>
			{:else}
				<Input
					id="{id}-realm"
					bind:value={form.realm}
					placeholder="Realm"
					autocomplete="off"
					spellcheck="false"
					class="min-w-0 flex-1 font-mono placeholder:font-sans"
					disabled={saving || discovering}
					onblur={() => touched.add('realm')}
					aria-invalid={problem('realm') ? true : undefined}
				/>
			{/if}
			<BlockedButton
				label={discovering ? 'Discovering…' : 'Discover'}
				icon="icon-[lucide--radar]"
				variant="outline"
				class="shrink-0"
				reason={saving ? 'Saving…' : discoverBlock}
				onclick={() => void discover()}
			/>
		</div>
	</FieldBlock>
	{#each LISTS as list (list.field)}
		<FieldBlock
			id="{id}-{list.field}"
			label={list.label}
			help={list.help}
			error={problem(list.field)}
		>
			<Textarea
				id="{id}-{list.field}"
				bind:value={form[list.field]}
				placeholder="Found via DNS"
				rows={3}
				spellcheck="false"
				autocomplete="off"
				class="max-h-40 font-mono text-xs placeholder:font-sans"
				disabled={saving || discovering}
				onblur={() => touched.add(list.field)}
				aria-invalid={problem(list.field) ? true : undefined}
			/>
		</FieldBlock>
	{/each}
</EditDialog>
