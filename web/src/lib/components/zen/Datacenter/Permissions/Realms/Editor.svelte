<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { OIDC_CALLBACK_PATH } from '$lib/api/auth';
	import { discoverRealm, setRealm } from '$lib/api/auth/permissions';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { AuthRealm, RealmDiscovery } from '$lib/types/auth';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, tick, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import Toggle from '../../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { typing } from '../../../typing.svelte';
	import BlockedButton from '../../Backups/BlockedButton.svelte';
	import Dot from '../../Backups/Dot.svelte';
	import { technicalDetail } from '../../Backups/shared';
	import Picker from '../Picker.svelte';
	import Tags from '../Tags.svelte';
	import { userError, type Option } from '../access.svelte';
	import type { AccessData } from '../data.svelte';

	let {
		realm,
		data,
		readOnly = false,
		onClose,
		onDone
	}: {
		realm?: AuthRealm;
		data: AccessData;
		readOnly?: boolean;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const REALM = /^[a-z][a-z0-9-]{0,31}$/;
	const DOMAIN = /^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$/;
	const PROMPTS = [
		{ value: '', label: 'Provider Default', detail: '' },
		{ value: 'login', label: 'login', detail: 'Ask for credentials every time' },
		{ value: 'consent', label: 'consent', detail: 'Ask for consent every time' },
		{ value: 'select_account', label: 'select_account', detail: 'Let the user pick an account' },
		{ value: 'none', label: 'none', detail: 'Never show the provider’s pages' }
	];

	const id = $props.id();
	const original = untrack(() => realm);
	const editing = original !== undefined;
	const base: AuthRealm = original ?? {
		name: '',
		label: '',
		issuer: '',
		clientId: '',
		hasSecret: false,
		scopes: 'openid profile email',
		usernameClaim: 'preferred_username',
		groupsClaim: '',
		groupMappings: [],
		autoCreate: false,
		queryUserInfo: true,
		prompt: '',
		acrValues: '',
		hostedDomains: '',
		sessionHours: 8,
		caCert: '',
		default: false,
		enabled: true
	};
	const words = (text: string) => text.split(/\s+/).filter(Boolean);
	const callback =
		typeof window === 'undefined'
			? OIDC_CALLBACK_PATH
			: `${window.location.origin}${OIDC_CALLBACK_PATH}`;
	const insecure = typeof window !== 'undefined' && window.location.protocol !== 'https:';
	const EDITABLE_CLAIMS = ['preferred_username', 'name', 'nickname'];
	let nextKey = base.groupMappings.length;

	let name = $state(base.name);
	let label = $state(base.label);
	let issuer = $state(base.issuer);
	let clientId = $state(base.clientId);
	let secret = $state('');
	let publicClient = $state(editing && !base.hasSecret);
	let revealed = $state(false);
	let scopes = $state(words(base.scopes));
	let usernameClaim = $state(base.usernameClaim);
	let groupsClaim = $state(base.groupsClaim);
	let sessionHours = $state(String(base.sessionHours));
	let enabled = $state(base.enabled);
	let isDefault = $state(base.default);
	let autoCreate = $state(base.autoCreate);
	let queryUserInfo = $state(base.queryUserInfo);
	let prompt = $state(base.prompt);
	let acr = $state(words(base.acrValues));
	let domains = $state(words(base.hostedDomains));
	let caCert = $state(base.caCert);
	let links = $state(
		base.groupMappings.map((mapping, index) => ({
			key: index,
			claim: mapping.claim,
			group: mapping.group
		}))
	);
	let advanced = $state(
		Boolean(
			base.prompt || base.acrValues || base.hostedDomains || base.caCert || !base.queryUserInfo
		)
	);
	let touched = $state({ name: false, issuer: false, clientId: false, sessionHours: false });
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let discovery = $state.raw<RealmDiscovery | null>(null);
	let discovering = $state(false);
	let discoverError = $state('');
	let discoveredFor = '';
	let advancedPanel = $state<HTMLElement>();
	let closed = false;

	onDestroy(() => (closed = true));

	let locked = $derived(saving || readOnly);
	let groups = $derived((data.groups ?? []).map((group) => group.name));
	let hours = $derived(Number(sessionHours));
	let issues = $derived({
		name: nameIssue(),
		label: [...label.trim()].length > 64 ? 'Up to 64 characters' : '',
		issuer: editing
			? ''
			: !issuer.trim()
				? 'Required'
				: validIssuer(issuer.trim())
					? ''
					: 'Must be an https:// address',
		clientId: editing || clientId.trim() ? '' : 'Required',
		secret: publicClient || secret || (editing && base.hasSecret) ? '' : 'Required',
		scopes: scopes.includes('openid') ? '' : 'Must include openid',
		usernameClaim: usernameClaim.trim() ? '' : 'Required',
		sessionHours: Number.isInteger(hours) && hours >= 1 && hours <= 168 ? '' : 'From 1 to 168',
		domains: domains.filter((domain) => !DOMAIN.test(domain.toLowerCase())).length
			? `Not a domain: ${domains.find((domain) => !DOMAIN.test(domain.toLowerCase()))}`
			: ''
	});
	let linkIssues = $derived(
		links.map((link) => ({
			claim: link.claim.trim() ? '' : 'Required',
			group: !link.group ? 'Required' : groups.includes(link.group) ? '' : 'Unknown group'
		}))
	);
	let noClaim = $derived(links.length > 0 && !groupsClaim.trim());
	let linksProblem = $derived(
		noClaim
			? 'Choose a groups claim above, or links never apply'
			: linkIssues.some((entry) => entry.group === 'Unknown group')
				? 'A linked group no longer exists'
				: attempted && linkIssues.some((entry) => entry.claim || entry.group)
					? 'Fill in both sides of every link'
					: ''
	);
	let invalid = $derived(
		Object.values(issues).some(Boolean) ||
			noClaim ||
			linkIssues.some((entry) => entry.claim || entry.group)
	);
	let claimNote = $derived(
		usernameClaim === 'email'
			? 'Sign-in is refused unless the provider marks the email as verified.'
			: EDITABLE_CLAIMS.includes(usernameClaim)
				? 'Check that people can’t change this claim themselves at the provider. The first sign-in whose claim matches a user added here takes over that user and their grants.'
				: ''
	);
	let providerNote = $derived.by(() => {
		if (!discovery) return '';
		const claims = discovery.claimsSupported ?? [];
		const supported = discovery.scopesSupported ?? [];
		const unknown = supported.length ? scopes.filter((scope) => !supported.includes(scope)) : [];
		return [
			claims.length && usernameClaim && !claims.includes(usernameClaim)
				? `The provider doesn’t list ${usernameClaim} among its claims, so sign-ins may get a generated name instead.`
				: '',
			unknown.length
				? `The provider doesn’t list these scopes and may refuse the sign-in: ${unknown.join(', ')}.`
				: ''
		]
			.filter(Boolean)
			.join(' ');
	});
	let open = $derived(advanced || (attempted && Boolean(issues.domains)));
	let payload = $derived<AuthRealm>({
		...base,
		name: editing ? base.name : name.trim(),
		label: label.trim(),
		issuer: editing ? base.issuer : issuer.trim(),
		clientId: editing ? base.clientId : clientId.trim(),
		scopes: scopes.join(' '),
		usernameClaim: usernameClaim.trim(),
		groupsClaim: groupsClaim.trim(),
		groupMappings: links.map((link) => ({ claim: link.claim.trim(), group: link.group })),
		autoCreate,
		queryUserInfo,
		prompt,
		acrValues: acr.join(' '),
		hostedDomains: domains.map((domain) => domain.toLowerCase()).join(' '),
		sessionHours: hours,
		caCert: caCert.trim(),
		default: isDefault,
		enabled
	});
	let changed = $derived(
		!editing ||
			secret !== '' ||
			publicClient !== !base.hasSecret ||
			JSON.stringify(payload) !== JSON.stringify({ ...base, label: base.label.trim() })
	);

	let scopeSuggestions = $derived(
		discovery?.scopesSupported?.length
			? discovery.scopesSupported
			: ['openid', 'profile', 'email', 'groups']
	);
	let usernameClaims = $derived(
		claimOptions(['preferred_username', 'email', 'sub', 'nickname', 'name'])
	);
	let groupClaims = $derived([
		{ value: '', label: 'Not Used', detail: 'Ignore the provider’s groups' },
		...claimOptions(['groups', 'roles'])
	]);

	function nameIssue(): string {
		if (editing) return '';
		const value = name.trim();
		if (!value) return 'Required';
		if (!REALM.test(value)) return 'Lowercase letters, digits and -, starting with a letter';
		if (value === 'pam' || value === 'sylve') return 'Reserved';
		if ((data.realms ?? []).some((entry) => entry.name === value)) return 'Already taken';
		return '';
	}

	function validIssuer(text: string): boolean {
		try {
			const url = new URL(text);
			return (
				url.protocol === 'https:' &&
				Boolean(url.host) &&
				!url.username &&
				!url.password &&
				!url.search &&
				!url.hash
			);
		} catch {
			return false;
		}
	}

	function claimOptions(defaults: string[]): Option[] {
		return [...new Set([...defaults, ...(discovery?.claimsSupported ?? [])])].map((claim) => ({
			value: claim,
			label: claim
		}));
	}

	function shown(field: keyof typeof issues, typed = false): string {
		const issue = issues[field];
		if (typed) {
			if (typing(`${id}-${field}`)) return '';
			if (!attempted && !(touched as Record<string, boolean>)[field]) return '';
		}
		return attempted || !issue.startsWith('Required') ? issue : '';
	}

	async function discover() {
		const address = editing ? base.issuer : issuer.trim();
		if (!validIssuer(address)) return;
		const key = `${address}\n${caCert.trim()}`;
		discoveredFor = key;
		discovering = true;
		discoverError = '';
		const result = await discoverRealm(address, caCert.trim()).catch(() => null);
		if (closed || discoveredFor !== key) return;
		discovering = false;
		if (result && !isAPIResponse(result)) {
			discovery = result;
			return;
		}
		discovery = null;
		discoverError = result
			? userError(result, 'Sylve couldn’t read the provider’s configuration.')
			: 'Sylve couldn’t reach the provider.';
	}

	function rediscover() {
		const address = editing ? base.issuer : issuer.trim();
		if (!readOnly && `${address}\n${caCert.trim()}` !== discoveredFor) void discover();
	}

	if (editing && !untrack(() => readOnly)) void discover();

	async function toggleAdvanced() {
		advanced = !open;
		if (!advanced) return;
		await tick();
		const viewport = advancedPanel?.closest<HTMLElement>('[data-slot="scroll-area-viewport"]');
		viewport?.scrollTo({ top: viewport.scrollHeight, behavior: 'smooth' });
	}

	async function copyCallback() {
		try {
			await navigator.clipboard.writeText(callback);
			toast.success('Redirect URI copied', { position: 'bottom-center' });
		} catch {
			toast.error('The redirect URI couldn’t be copied', { position: 'bottom-center' });
		}
	}

	async function submit() {
		attempted = true;
		if (readOnly || saving || invalid || !changed) return;
		const fallback = editing ? 'The realm couldn’t be saved.' : 'The realm couldn’t be created.';
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const response = await setRealm(payload, publicClient ? '' : secret || undefined, !editing);
			if (closed) return;
			if (response.status !== 'success') {
				saveError = userError(response, fallback);
				saveDetail = technicalDetail(response);
				return;
			}
			if (response.message === 'realm_sessions_not_ended') {
				toast.warning(
					`Saved ${payload.label || payload.name}, but people signed in through it couldn’t be signed out. Their sessions end when they expire.`,
					{ position: 'bottom-center' }
				);
			} else {
				toast.success(
					editing
						? `Saved ${payload.label || payload.name}`
						: `Created ${payload.label || payload.name}`,
					{ position: 'bottom-center' }
				);
			}
			onDone();
			onClose();
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

{#snippet fixed(fieldId: string, value: string, mono = false)}
	<Tooltip.Root delayDuration={300}>
		<Tooltip.Trigger>
			{#snippet child({ props })}
				<div {...props} class="cursor-help">
					<Input
						id={fieldId}
						{value}
						disabled
						class="pointer-events-none {mono ? 'font-mono text-sm' : ''}"
						aria-describedby="{fieldId}-fixed"
					/>
					<span id="{fieldId}-fixed" class="sr-only">Fixed once the realm is created</span>
				</div>
			{/snippet}
		</Tooltip.Trigger>
		<Tooltip.Content side="top" sideOffset={6} class="z-60">
			Fixed once the realm is created. A different provider needs a new realm.
		</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

<EditDialog
	title={readOnly
		? base.label || base.name
		: editing
			? `Edit ${base.label || base.name}`
			: 'New Realm'}
	icon="icon-[mdi--login-variant]"
	description={readOnly
		? 'How this realm signs people in.'
		: editing
			? 'Change how this realm signs people in.'
			: 'Add an OpenID Connect provider.'}
	size="sm:max-w-2xl"
	readonly={readOnly}
	action={editing ? 'Save Changes' : 'Create Realm'}
	busy={editing ? 'Saving…' : 'Creating…'}
	{saving}
	{changed}
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	<section class="space-y-4" aria-label="Provider">
		<div class="grid gap-4 sm:grid-cols-2">
			<FieldBlock
				id="{id}-name"
				label="Name"
				help="People sign in as username@name. Lowercase letters, digits and -, starting with a letter. It can’t be changed later."
				error={shown('name', true)}
			>
				{#if editing}
					{@render fixed(`${id}-name`, base.name, true)}
				{:else}
					<Input
						id="{id}-name"
						value={name}
						placeholder="Realm Name"
						autocomplete="off"
						autocapitalize="none"
						spellcheck={false}
						disabled={locked}
						oninput={(event) => (name = event.currentTarget.value)}
						onblur={() => (touched.name = true)}
						aria-invalid={shown('name', true) ? true : undefined}
						aria-describedby={shown('name', true) ? `${id}-name-error` : undefined}
					/>
				{/if}
			</FieldBlock>
			<FieldBlock
				id="{id}-label"
				label="Label"
				help="Shown on the sign-in page and across Sylve. Uses the name when empty."
				error={shown('label')}
			>
				<Input
					id="{id}-label"
					value={label}
					placeholder="Optional"
					autocomplete="off"
					disabled={locked}
					oninput={(event) => (label = event.currentTarget.value)}
					aria-invalid={shown('label') ? true : undefined}
					aria-describedby={shown('label') ? `${id}-label-error` : undefined}
				/>
			</FieldBlock>
		</div>

		<FieldBlock
			id="{id}-issuer"
			label="Issuer"
			help="The provider’s issuer address, as shown in its OpenID configuration. Sylve reads the configuration when you leave this field."
			error={shown('issuer', true)}
		>
			{#if editing}
				{@render fixed(`${id}-issuer`, base.issuer, true)}
			{:else}
				<Input
					id="{id}-issuer"
					value={issuer}
					placeholder="Issuer URL"
					autocomplete="off"
					autocapitalize="none"
					spellcheck={false}
					disabled={locked}
					class="font-mono text-sm"
					oninput={(event) => (issuer = event.currentTarget.value)}
					onblur={() => {
						touched.issuer = true;
						rediscover();
					}}
					aria-invalid={shown('issuer', true) ? true : undefined}
					aria-describedby={shown('issuer', true) ? `${id}-issuer-error` : undefined}
				/>
			{/if}
			{#if discovering || discovery || discoverError}
				<div
					class="flex min-h-6 flex-wrap items-center justify-between gap-2 text-xs"
					role="status"
				>
					{#if discovering}
						<span class="text-muted-foreground flex items-center gap-2">
							<Dot tone="muted" busy />Reading the provider’s configuration…
						</span>
					{:else if discovery}
						<span class="flex min-w-0 items-center gap-2">
							<Dot tone="good" />Found ·
							{['Authorization', 'Token', discovery.userInfoEndpoint ? 'UserInfo' : '']
								.filter(Boolean)
								.join(', ')}
						</span>
					{:else}
						<span class="text-destructive flex min-w-0 items-center gap-2 break-words">
							<Dot tone="danger" />{discoverError}
						</span>
					{/if}
					{#if !discovering && !readOnly}
						<button
							type="button"
							class="text-zen-highlight-foreground focus-visible:ring-ring shrink-0 rounded-sm underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
							onclick={() => void discover()}
						>
							Check Again
						</button>
					{/if}
				</div>
			{/if}
		</FieldBlock>

		<div class="grid gap-4 sm:grid-cols-2">
			<FieldBlock
				id="{id}-clientId"
				label="Client ID"
				help="The client ID the provider gave Sylve. It can’t be changed later."
				error={shown('clientId', true)}
			>
				{#if editing}
					{@render fixed(`${id}-clientId`, base.clientId, true)}
				{:else}
					<Input
						id="{id}-clientId"
						value={clientId}
						placeholder="Client ID"
						autocomplete="off"
						autocapitalize="none"
						spellcheck={false}
						disabled={locked}
						class="font-mono text-sm"
						oninput={(event) => (clientId = event.currentTarget.value)}
						onblur={() => (touched.clientId = true)}
						aria-invalid={shown('clientId', true) ? true : undefined}
						aria-describedby={shown('clientId', true) ? `${id}-clientId-error` : undefined}
					/>
				{/if}
			</FieldBlock>
			<FieldBlock
				id="{id}-secret"
				label="Client Secret"
				help={editing && base.hasSecret
					? 'Leave empty to keep the stored secret.'
					: 'The client secret the provider gave Sylve. Turn on Public Client if it gave none.'}
				error={publicClient ? '' : shown('secret')}
			>
				<div class="flex items-center gap-2">
					<Input
						id="{id}-secret"
						type={revealed ? 'text' : 'password'}
						value={publicClient ? '' : secret}
						placeholder={publicClient
							? 'Not Used'
							: editing && base.hasSecret
								? 'Unchanged'
								: 'Client Secret'}
						autocomplete="new-password"
						spellcheck={false}
						disabled={locked || publicClient}
						class="min-w-0 flex-1 font-mono text-sm"
						oninput={(event) => (secret = event.currentTarget.value)}
						aria-invalid={!publicClient && shown('secret') ? true : undefined}
						aria-describedby={!publicClient && shown('secret') ? `${id}-secret-error` : undefined}
					/>
					<Button
						type="button"
						variant="outline"
						size="icon"
						class="size-9 shrink-0"
						disabled={locked || publicClient}
						onclick={() => (revealed = !revealed)}
						aria-label={revealed ? 'Hide secret' : 'Show secret'}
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
		<Toggle
			id="{id}-public"
			label="Public Client"
			help={editing && base.hasSecret
				? 'Turn on if the provider has no secret for Sylve. Saving removes the stored secret.'
				: 'Turn on if the provider gave Sylve no client secret.'}
			checked={publicClient}
			disabled={locked}
			onChange={(value) => (publicClient = value)}
		/>
		<FieldBlock
			id="{id}-callback"
			label="Redirect URI"
			help="Register this at the provider. It’s the address this browser reached Sylve at, so behind a reverse proxy it’s the proxy’s public address. Add the same path for every other address people sign in at."
			labelFor={false}
		>
			<div class="flex items-center gap-2">
				<code
					class="bg-muted min-w-0 flex-1 truncate rounded-md border px-3 py-2 font-mono text-xs"
					title={callback}>{callback}</code
				>
				<Button
					type="button"
					variant="outline"
					size="icon"
					class="size-9 shrink-0"
					onclick={() => void copyCallback()}
					aria-label="Copy redirect URI"
				>
					<span class="icon-[lucide--copy] size-4" aria-hidden="true"></span>
				</Button>
			</div>
			{#if insecure}
				<p class="text-xs text-amber-600 dark:text-amber-400">
					Sylve is open over HTTP here, and realm sign-in only works over HTTPS. Open Sylve at its
					HTTPS address and register the redirect URI shown there.
				</p>
			{/if}
		</FieldBlock>
	</section>

	<section class="space-y-4 border-t pt-4" aria-label="Sign-In">
		<FieldBlock
			id="{id}-scopes"
			label="Scopes"
			help="What Sylve asks the provider for. openid is required; add groups to use the provider’s groups. Suggestions come from the provider when Sylve could read its configuration."
			error={shown('scopes')}
		>
			<Tags
				id="{id}-scopes"
				values={scopes}
				suggestions={scopeSuggestions}
				placeholder="Add Scopes"
				disabled={locked}
				invalid={Boolean(shown('scopes'))}
				describedBy={shown('scopes') ? `${id}-scopes-error` : undefined}
				onChange={(values) => (scopes = values)}
			/>
		</FieldBlock>
		<div class="grid gap-4 sm:grid-cols-3">
			<FieldBlock
				id="{id}-usernameClaim"
				label="Username Claim"
				help="Names new users and matches users added by hand. Existing users keep their name."
				error={shown('usernameClaim')}
			>
				<Picker
					id="{id}-usernameClaim"
					value={usernameClaim}
					options={usernameClaims}
					placeholder="Choose a Claim"
					search="Search or type a claim…"
					empty="Type a claim name to use it."
					custom={(typed) => (/^\S+$/.test(typed) ? typed : '')}
					disabled={locked}
					invalid={Boolean(shown('usernameClaim'))}
					onChange={(value) => (usernameClaim = value)}
				/>
			</FieldBlock>
			<FieldBlock
				id="{id}-groupsClaim"
				label="Groups Claim"
				help="A list of group names, or an object whose keys are the names (like Zitadel roles). Group links below use it."
			>
				<Picker
					id="{id}-groupsClaim"
					value={groupsClaim}
					options={groupClaims}
					placeholder="Not Used"
					search="Search or type a claim…"
					empty="Type a claim name to use it."
					custom={(typed) => (/^\S+$/.test(typed) ? typed : '')}
					disabled={locked}
					onChange={(value) => (groupsClaim = value)}
				/>
			</FieldBlock>
			<FieldBlock
				id="{id}-sessionHours"
				label="Session Hours"
				help="How long a sign-in lasts, from 1 to 168 hours. Changes at the provider show at the next sign-in."
				error={shown('sessionHours', true)}
			>
				<Input
					id="{id}-sessionHours"
					type="number"
					min={1}
					max={168}
					value={sessionHours}
					placeholder="Hours"
					disabled={locked}
					oninput={(event) => (sessionHours = event.currentTarget.value)}
					onblur={() => (touched.sessionHours = true)}
					aria-invalid={shown('sessionHours', true) ? true : undefined}
					aria-describedby={shown('sessionHours', true) ? `${id}-sessionHours-error` : undefined}
				/>
			</FieldBlock>
		</div>
		{#if claimNote || providerNote}
			<div class="space-y-1 text-xs text-amber-600 dark:text-amber-400" role="status">
				{#if claimNote}<p>{claimNote}</p>{/if}
				{#if providerNote}<p>{providerNote}</p>{/if}
			</div>
		{/if}
		<div class="grid gap-2 sm:grid-cols-3">
			<Toggle
				id="{id}-enabled"
				label="Enabled"
				help="Only enabled realms are offered on the sign-in page. Disabling a realm signs its users out."
				checked={enabled}
				disabled={locked}
				onChange={(value) => {
					enabled = value;
					if (!value) isDefault = false;
				}}
			/>
			<Toggle
				id="{id}-default"
				label="Default"
				help="Preselected on the sign-in page. Only one realm can be the default, and it must be enabled."
				checked={isDefault}
				disabled={locked || !enabled}
				onChange={(value) => (isDefault = value)}
			/>
			<Toggle
				id="{id}-autoCreate"
				label="Create on Sign-In"
				help="Create a user the first time someone signs in. When off, only users added by hand can sign in. New users have no access until they get a grant."
				checked={autoCreate}
				disabled={locked}
				onChange={(value) => (autoCreate = value)}
			/>
		</div>
	</section>

	<section class="space-y-3 border-t pt-4" aria-label="Group Links">
		<div class="flex min-h-9 items-center justify-between gap-3">
			<h3 class="flex flex-wrap items-baseline gap-x-1 text-sm font-medium">
				Group Links
				{#if linksProblem}
					<span class="text-destructive text-xs font-normal">({linksProblem})</span>
				{/if}
			</h3>
			{#if !readOnly}
				<BlockedButton
					label="Add Link"
					icon="icon-[lucide--plus]"
					variant="outline"
					reason={saving
						? 'Wait until the realm is saved'
						: groups.length === 0
							? 'Create a group on the Groups page first'
							: ''}
					onclick={() => (links = [...links, { key: nextKey++, claim: '', group: '' }])}
				/>
			{/if}
		</div>
		<p class="text-muted-foreground text-xs">
			A link makes realm users in a provider group members of a permission group. Link changes apply
			right away; a change to someone’s groups at the provider applies at their next sign-in. A
			leading / in Keycloak’s group paths is ignored; otherwise names must match exactly, including
			case.
		</p>
		{#if links.length === 0}
			<p class="text-muted-foreground rounded-md border border-dashed px-3 py-3 text-sm">
				No links.
			</p>
		{:else}
			<ul class="space-y-2">
				{#each links as link, index (link.key)}
					{@const problem = linkIssues[index]}
					<li class="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)_auto] items-center gap-2">
						<Input
							value={link.claim}
							placeholder="Provider Group"
							autocomplete="off"
							spellcheck={false}
							disabled={locked}
							class="font-mono text-sm"
							aria-label="Provider group {index + 1}"
							aria-invalid={attempted && problem.claim ? true : undefined}
							oninput={(event) => (link.claim = event.currentTarget.value)}
						/>
						<span class="icon-[lucide--arrow-right] text-muted-foreground size-4" aria-hidden="true"
						></span>
						<Select.Root
							type="single"
							value={link.group}
							onValueChange={(value) => (link.group = value)}
							disabled={locked}
						>
							<Select.Trigger
								class="bg-background aria-invalid:border-destructive h-9 w-full dark:hover:bg-input/30"
								aria-label="Permission group {index + 1}"
								aria-invalid={(attempted && problem.group) || problem.group === 'Unknown group'
									? true
									: undefined}
							>
								<span class="truncate {link.group ? '' : 'text-muted-foreground'}">
									{link.group || 'Permission Group'}
								</span>
							</Select.Trigger>
							<Select.Content class="z-60">
								{#each groups as group (group)}
									<Select.Item value={group} label={group} />
								{/each}
							</Select.Content>
						</Select.Root>
						<Button
							type="button"
							variant="outline"
							size="icon"
							class="hover:text-destructive size-9"
							disabled={locked}
							aria-label="Remove link {index + 1}"
							onclick={() => (links = links.filter((entry) => entry.key !== link.key))}
						>
							<span class="icon-[lucide--trash-2] size-4" aria-hidden="true"></span>
						</Button>
					</li>
				{/each}
			</ul>
		{/if}
	</section>

	<section class="space-y-4 border-t pt-4" aria-label="Advanced">
		<button
			type="button"
			class="focus-visible:ring-ring flex w-full items-center justify-between rounded-sm text-sm font-medium focus-visible:ring-2 focus-visible:outline-none"
			aria-expanded={open}
			aria-controls="{id}-advanced"
			onclick={() => void toggleAdvanced()}
		>
			Advanced
			<span
				class="icon-[lucide--chevron-down] text-muted-foreground size-4 transition-transform {open
					? 'rotate-180'
					: ''}"
				aria-hidden="true"
			></span>
		</button>
		{#if open}
			<div id="{id}-advanced" class="space-y-4" bind:this={advancedPanel}>
				<div class="grid gap-4 sm:grid-cols-2">
					<FieldBlock
						id="{id}-prompt"
						label="Prompt"
						help="Asks the provider to show its sign-in, consent or account picker every time."
					>
						<Select.Root
							type="single"
							value={prompt}
							onValueChange={(value) => (prompt = value)}
							disabled={locked}
						>
							<Select.Trigger
								id="{id}-prompt"
								class="bg-background h-9 w-full dark:hover:bg-input/30"
							>
								<span class="truncate">
									{PROMPTS.find((entry) => entry.value === prompt)?.label ?? prompt}
								</span>
							</Select.Trigger>
							<Select.Content class="z-60">
								{#each PROMPTS as entry (entry.value)}
									<Select.Item value={entry.value} label={entry.label}>
										<span class="flex min-w-0 flex-col">
											<span class={entry.value ? 'font-mono text-sm' : ''}>{entry.label}</span>
											{#if entry.detail}
												<span class="text-muted-foreground text-xs">{entry.detail}</span>
											{/if}
										</span>
									</Select.Item>
								{/each}
							</Select.Content>
						</Select.Root>
					</FieldBlock>
					<FieldBlock
						id="{id}-acr"
						label="ACR Values"
						help="The provider’s ID token must carry one of these. Leave empty for providers without acr."
					>
						<Tags
							id="{id}-acr"
							values={acr}
							suggestions={discovery?.acrValuesSupported ?? []}
							placeholder="Not Required"
							disabled={locked}
							onChange={(values) => (acr = values)}
						/>
					</FieldBlock>
				</div>
				<FieldBlock
					id="{id}-domains"
					label="Hosted Domains"
					help="Google only: just accounts of these Workspace domains (the hd claim) may sign in. Leave empty for other providers."
					error={shown('domains')}
				>
					<Tags
						id="{id}-domains"
						values={domains}
						placeholder="Any Domain"
						disabled={locked}
						invalid={Boolean(shown('domains'))}
						describedBy={shown('domains') ? `${id}-domains-error` : undefined}
						onChange={(values) => (domains = values)}
					/>
				</FieldBlock>
				<FieldBlock
					id="{id}-ca"
					label="CA Certificate"
					help="Only for a provider whose certificate comes from a private CA. Paste the CA in PEM form."
				>
					<Textarea
						id="{id}-ca"
						value={caCert}
						placeholder="Optional"
						rows={4}
						spellcheck={false}
						disabled={locked}
						class="max-h-44 font-mono text-xs"
						oninput={(event) => (caCert = event.currentTarget.value)}
						onblur={rediscover}
					/>
				</FieldBlock>
				<Toggle
					id="{id}-userinfo"
					label="Query UserInfo"
					help="Also read the provider’s UserInfo endpoint at sign-in, for claims missing from the ID token."
					checked={queryUserInfo}
					disabled={locked}
					onChange={(value) => (queryUserInfo = value)}
				/>
			</div>
		{/if}
	</section>
</EditDialog>
