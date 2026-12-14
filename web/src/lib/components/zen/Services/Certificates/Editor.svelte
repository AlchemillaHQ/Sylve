<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		checkCertificateDomain,
		createCertificate,
		updateCertificate
	} from '$lib/api/services/certificates';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import type {
		Certificate,
		CertificateDomainCheck,
		CertificateInput
	} from '$lib/types/services/certificates';
	import type { DynamicDNSEntry } from '$lib/types/services/dynamic-dns';
	import { getAPIErrorText, isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import Segmented from '../../Containers/Spec/Segmented.svelte';
	import Picker from '../../Datacenter/Permissions/Picker.svelte';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import {
		cleanDomain,
		domainSuggestions,
		KINDS,
		managedEntries,
		problems,
		serverProblem,
		typeLabel,
		type Field,
		type Form,
		type Kind
	} from './certificates';

	let {
		hostname,
		certificates,
		entries,
		certificate = null,
		onClose,
		onSaved
	}: {
		hostname: string;
		certificates: Certificate[];
		entries: DynamicDNSEntry[];
		certificate?: Certificate | null;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const host = untrack(() => hostname);
	const editing = untrack(() => certificate);
	const managed = untrack(() => managedEntries(entries));
	const suggestions = untrack(() =>
		domainSuggestions(entries).map((domain) => ({ value: domain, label: domain }))
	);
	const lifetime = new AbortController();

	let form = $state<Form>(
		editing
			? {
					kind: editing.type as Kind,
					name: editing.name,
					domain: editing.domain,
					entry: editing.dynamicDnsEntryId ? String(editing.dynamicDnsEntryId) : '',
					staging: editing.staging,
					certificate: '',
					privateKey: '',
					validateDomain: true
				}
			: {
					kind: managed.length ? 'sylve-managed' : '',
					name: managed[0]?.hostname ?? '',
					domain: '',
					entry: managed[0] ? String(managed[0].id) : '',
					staging: false,
					certificate: '',
					privateKey: '',
					validateDomain: true
				}
	);
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');
	let detail = $state('');
	let serverErrors = $state<Partial<Record<Field, { message: string; value: string }>>>({});
	let checking = $state(false);
	let check = $state.raw<{
		domain: string;
		result: CertificateDomainCheck | null;
		failure: string;
	} | null>(null);

	let kind = $derived(form.kind);
	let issues = $derived(problems(form, certificates, editing, entries));
	let valid = $derived(Object.keys(issues).length === 0);
	let domain = $derived(cleanDomain(form.domain));
	let checked = $derived(check && check.domain === domain ? check : null);
	let reissue = $derived(
		kind === 'lets-encrypt' &&
			(!editing || domain !== editing.domain || form.staging !== editing.staging)
	);

	let note = $derived.by(() => {
		const parts: string[] = [];
		if (kind === 'sylve-managed') {
			parts.push(
				editing
					? 'Only the name can change. Sylve.app renews the certificate automatically.'
					: 'Sylve makes the private key on this node and asks Sylve.app for the certificate. It’s issued in the background and renews automatically.'
			);
		} else if (kind === 'lets-encrypt') {
			parts.push(
				'Let’s Encrypt checks the domain by connecting to this node on port 443, so it must be reachable from the internet.',
				editing
					? 'Changing the domain or environment requests a new certificate.'
					: 'Requesting it can take a minute.'
			);
		} else if (kind === 'self-signed') {
			parts.push(
				editing && domain !== editing.domain
					? 'Saving makes a new certificate for the new domain.'
					: 'Sylve makes the certificate and its private key on this node.'
			);
		} else if (editing) {
			parts.push('Leave both fields empty to keep the current certificate and key.');
		}
		if (editing?.active)
			parts.push('Sylve uses this certificate, so changes take effect when it restarts.');
		return parts.join(' ');
	});

	onDestroy(() => lifetime.abort());

	function problem(field: Field): string {
		const server = serverErrors[field];
		if (server && server.value === JSON.stringify(form)) return server.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	function kindBlock(value: Kind): string {
		if (value === 'sylve-managed' && !managed.length) {
			return 'Set up a Sylve.app name under Services › Dynamic DNS first.';
		}
		return '';
	}

	function choose(value: Kind) {
		form.kind = value;
		if (value === 'sylve-managed' && !form.entry && managed[0]) {
			form.entry = String(managed[0].id);
		}
		if (value === 'sylve-managed' && !form.name.trim()) {
			form.name = managed.find((entry) => String(entry.id) === form.entry)?.hostname ?? '';
		}
		if (value !== 'imported') {
			form.certificate = '';
			form.privateKey = '';
		}
	}

	function chooseEntry(value: string) {
		const previous = managed.find((entry) => String(entry.id) === form.entry)?.hostname;
		form.entry = value;
		const next = managed.find((entry) => String(entry.id) === value)?.hostname ?? '';
		if (!form.name.trim() || form.name === previous) form.name = next;
	}

	async function checkDomain() {
		if (checking || !domain || issues.domain) {
			touched.add('domain');
			return;
		}
		const target = domain;
		checking = true;
		try {
			const result = await checkCertificateDomain(target, host, lifetime.signal);
			if (lifetime.signal.aborted) return;
			check = isAPIResponse(result)
				? {
						domain: target,
						result: null,
						failure: getAPIErrorText(result).replace(/^domain check failed:\s*/i, '')
					}
				: { domain: target, result, failure: '' };
		} catch {
			if (!lifetime.signal.aborted) {
				check = { domain: target, result: null, failure: 'Sylve couldn’t be reached.' };
			}
		} finally {
			if (!lifetime.signal.aborted) checking = false;
		}
	}

	async function load(field: 'certificate' | 'privateKey', event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		input.value = '';
		if (!file) return;
		if (file.size > 1 << 20) {
			toast.error(`${file.name} is larger than 1 MiB`, { position: 'bottom-center' });
			return;
		}
		form[field] = await file.text();
		touched.add(field);
	}

	async function save() {
		attempted = true;
		if (saving || !valid || !kind) return;
		const entry = managed.find((candidate) => String(candidate.id) === form.entry);
		const certificatePEM = form.certificate.trim();
		const privateKeyPEM = form.privateKey.trim();
		const input: CertificateInput = {
			name: form.name.trim(),
			type: kind,
			domain:
				kind === 'sylve-managed'
					? (editing?.domain ?? entry?.hostname ?? '')
					: cleanDomain(form.domain),
			...(kind === 'sylve-managed' && !editing && entry ? { dynamicDnsEntryId: entry.id } : {}),
			staging: kind === 'lets-encrypt' && form.staging,
			validateDomain: kind === 'imported' && form.validateDomain,
			...(kind === 'imported' && certificatePEM ? { certificate: certificatePEM } : {}),
			...(kind === 'imported' && privateKeyPEM ? { privateKey: privateKeyPEM } : {})
		};
		const snapshot = JSON.stringify(form);
		saving = true;
		error = '';
		detail = '';
		try {
			const result = editing
				? await updateCertificate(editing.id, input, host)
				: await createCertificate(input, host);
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(result)) {
				const found = serverProblem(result, kind);
				if (found.field) {
					serverErrors[found.field] = { message: found.message, value: snapshot };
					if (found.detail) detail = found.detail;
				} else {
					error = found.message;
					detail = found.detail;
				}
				return;
			}
			toast.success(
				!editing && kind === 'sylve-managed'
					? `Asked Sylve.app for a certificate for ${result.domain}`
					: editing?.active || editing?.pending
						? `Saved ${result.name}. Sylve uses the change after it restarts.`
						: `${editing ? 'Saved' : 'Created'} ${result.name}`,
				{ position: 'bottom-center' }
			);
			onSaved();
			onClose();
		} catch {
			if (!lifetime.signal.aborted) error = 'The certificate couldn’t be saved.';
		} finally {
			if (!lifetime.signal.aborted) saving = false;
		}
	}
</script>

{#snippet pem(field: 'certificate' | 'privateKey', label: string, help: string, begin: string)}
	<FieldBlock id="{id}-{field}" {label} {help} error={problem(field)}>
		{#snippet extra()}
			<label
				class="border-input hover:bg-accent hover:text-accent-foreground inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border px-2.5 text-xs font-medium shadow-xs {saving
					? 'pointer-events-none opacity-50'
					: ''}"
			>
				<span class="icon-[lucide--file-up] size-3.5" aria-hidden="true"></span>
				Open File…
				<input
					type="file"
					class="sr-only"
					accept=".pem,.crt,.cer,.key,text/plain"
					disabled={saving}
					onchange={(event) => void load(field, event)}
				/>
			</label>
		{/snippet}
		<Textarea
			id="{id}-{field}"
			bind:value={form[field]}
			placeholder={editing ? 'Unchanged' : begin}
			rows={6}
			spellcheck="false"
			autocomplete="off"
			class="max-h-56 font-mono text-xs placeholder:font-sans"
			disabled={saving}
			onblur={() => touched.add(field)}
			aria-invalid={problem(field) ? true : undefined}
		/>
	</FieldBlock>
{/snippet}

<EditDialog
	title={editing ? `Edit ${editing.name}` : 'New Certificate'}
	icon="icon-[lucide--shield-check]"
	description={editing
		? `${typeLabel(editing)} certificate for ${editing.domain}.`
		: 'Add a certificate for Sylve’s web interface.'}
	{saving}
	changed={!(attempted && !valid)}
	{error}
	{detail}
	size="sm:max-w-2xl"
	action={editing ? 'Save Changes' : 'Create Certificate'}
	busy={reissue ? 'Requesting…' : editing ? 'Saving…' : 'Creating…'}
	onSubmit={() => void save()}
	{onClose}
>
	{#if !editing}
		<FieldBlock id="{id}-kind" label="Type" labelFor={false} error={problem('kind')}>
			<div role="radiogroup" aria-labelledby="{id}-kind-heading" class="grid gap-2 sm:grid-cols-2">
				{#each KINDS as option (option.value)}
					{@const blocked = kindBlock(option.value)}
					{@const selected = form.kind === option.value}
					<button
						type="button"
						role="radio"
						aria-checked={selected}
						disabled={saving || Boolean(blocked)}
						title={blocked || undefined}
						class="focus-visible:ring-ring grid gap-1 rounded-lg border p-3 text-left transition-colors focus-visible:ring-2 focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-50 {selected
							? 'border-zen-highlight-foreground bg-zen-highlight/40'
							: 'hover:bg-muted/50'}"
						onclick={() => choose(option.value)}
					>
						<span class="flex items-center gap-2 text-sm font-medium">
							<span
								class="{option.icon} size-4 {selected ? 'text-zen-highlight-foreground' : ''}"
								aria-hidden="true"
							></span>
							{option.label}
						</span>
						<span class="text-muted-foreground text-xs leading-5">{blocked || option.summary}</span>
					</button>
				{/each}
			</div>
		</FieldBlock>
	{/if}

	{#if kind}
		<div class="grid gap-4 sm:grid-cols-2">
			<FieldBlock
				id="{id}-name"
				label="Name"
				help="What the certificate is called in Sylve. It isn’t part of the certificate."
				error={problem('name')}
				class={kind === 'lets-encrypt' ? '' : 'sm:col-span-2'}
			>
				<Input
					id="{id}-name"
					bind:value={form.name}
					placeholder="Name"
					autocomplete="off"
					disabled={saving}
					onblur={() => touched.add('name')}
					aria-invalid={problem('name') ? true : undefined}
				/>
			</FieldBlock>

			{#if kind === 'lets-encrypt'}
				<FieldBlock
					id="{id}-environment"
					label="Environment"
					help="Staging issues test certificates that browsers don’t trust, without counting against Let’s Encrypt’s limits. Use it to try your setup first."
					labelFor={false}
				>
					<Segmented
						label="Environment"
						options={[
							{ value: 'production', label: 'Production' },
							{ value: 'staging', label: 'Staging' }
						]}
						value={form.staging ? 'staging' : 'production'}
						disabled={saving}
						onChange={(value) => (form.staging = value === 'staging')}
					/>
				</FieldBlock>
			{/if}

			{#if kind === 'sylve-managed'}
				{#if editing}
					<FieldBlock id="{id}-domain" label="Domain" labelFor={false} class="sm:col-span-2">
						<p class="font-mono text-sm">{editing.domain}</p>
					</FieldBlock>
				{:else}
					<FieldBlock
						id="{id}-entry"
						label="Sylve.app Name"
						help="The name from Services › Dynamic DNS that the certificate is for."
						error={problem('entry')}
						class="sm:col-span-2"
					>
						<Select.Root
							type="single"
							value={form.entry}
							disabled={saving}
							onValueChange={chooseEntry}
						>
							<Select.Trigger
								id="{id}-entry"
								class="bg-background h-9 w-full font-mono dark:hover:bg-input/30"
								aria-invalid={problem('entry') ? true : undefined}
							>
								<span class="truncate {form.entry ? '' : 'text-muted-foreground font-sans'}">
									{managed.find((entry) => String(entry.id) === form.entry)?.hostname ??
										'Choose a Name'}
								</span>
							</Select.Trigger>
							<Select.Content class="z-60">
								{#each managed as entry (entry.id)}
									<Select.Item value={String(entry.id)} label={entry.hostname}>
										<span class="font-mono">{entry.hostname}</span>
										{#if !entry.enabled}
											<span class="text-muted-foreground ml-auto text-xs">Updates Off</span>
										{/if}
									</Select.Item>
								{/each}
							</Select.Content>
						</Select.Root>
					</FieldBlock>
				{/if}
			{:else}
				<FieldBlock
					id="{id}-domain"
					label="Domain"
					help={kind === 'lets-encrypt'
						? 'The host name people use to reach Sylve, such as sylve.example.com. It must point to this node.'
						: 'The host name people use to reach Sylve, such as sylve.example.com. Wildcards like *.example.com and IP addresses work too.'}
					error={problem('domain')}
					class="sm:col-span-2"
				>
					{#snippet extra()}
						{#if kind === 'lets-encrypt'}
							<Button
								type="button"
								variant="outline"
								size="sm"
								class="h-7 gap-1.5 text-xs"
								disabled={saving || checking}
								onclick={() => void checkDomain()}
							>
								<span
									class="{checking
										? 'icon-[lucide--loader-circle] animate-spin'
										: 'icon-[lucide--radar]'} size-3.5"
									aria-hidden="true"
								></span>
								{checking ? 'Checking…' : 'Check DNS'}
							</Button>
						{/if}
					{/snippet}
					<Picker
						id="{id}-domain"
						value={form.domain}
						options={suggestions}
						placeholder="Choose or Type a Domain"
						search="Search or type a domain…"
						empty="Type the domain."
						custom={(typed) => (/\s/.test(typed) ? '' : typed.trim().toLowerCase())}
						exact
						disabled={saving}
						invalid={Boolean(problem('domain'))}
						onChange={(value) => {
							form.domain = value;
							touched.add('domain');
						}}
					/>
					{#if kind === 'lets-encrypt' && checked}
						<div class="flex items-start gap-2 text-xs leading-5" role="status">
							{#if checked.result?.matches}
								<span
									class="icon-[lucide--circle-check] mt-0.5 size-3.5 shrink-0 text-emerald-600 dark:text-emerald-400"
									aria-hidden="true"
								></span>
								<p>
									{checked.domain} points to this node ({checked.result.resolved.join(', ')}).
								</p>
							{:else if checked.result}
								<span
									class="icon-[lucide--triangle-alert] mt-0.5 size-3.5 shrink-0 text-amber-600 dark:text-amber-400"
									aria-hidden="true"
								></span>
								<p>
									{checked.domain} points to {checked.result.resolved.join(', ')}, but this node’s
									public address is {checked.result.publicAddresses.join(', ') || 'unknown'}.
								</p>
							{:else}
								<span
									class="icon-[lucide--triangle-alert] mt-0.5 size-3.5 shrink-0 text-amber-600 dark:text-amber-400"
									aria-hidden="true"
								></span>
								<p>Couldn’t check {checked.domain}: {checked.failure}</p>
							{/if}
						</div>
					{/if}
				</FieldBlock>
			{/if}
		</div>

		{#if kind === 'imported'}
			<div class="grid gap-4 sm:grid-cols-2">
				{@render pem(
					'certificate',
					'Certificate',
					'The certificate in PEM form, followed by any intermediate certificates.',
					'-----BEGIN CERTIFICATE-----'
				)}
				{@render pem(
					'privateKey',
					'Private Key',
					'The private key for the certificate, in PEM form and not password protected.',
					'-----BEGIN PRIVATE KEY-----'
				)}
			</div>
			<Toggle
				id="{id}-validate"
				label="Check It Matches the Domain"
				help="Refuse a certificate that isn’t issued for the domain above. Sylve always checks the certificate it uses."
				checked={form.validateDomain}
				disabled={saving}
				onChange={(value) => (form.validateDomain = value)}
			/>
		{/if}

		{#if note}
			<p class="text-muted-foreground text-xs leading-5">{note}</p>
		{/if}
	{/if}
</EditDialog>
