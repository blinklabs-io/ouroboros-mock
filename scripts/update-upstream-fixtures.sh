#!/usr/bin/env bash

set -euo pipefail

ROOT_DIR=$(
	cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd
)
DEST_DIR="${ROOT_DIR}/fixtures/upstream"
WORK_DIR=$(mktemp -d "${TMPDIR:-/tmp}/ouroboros-mock-fixtures.XXXXXX")

OUROBOROS_CONSENSUS_REVISION=${OUROBOROS_CONSENSUS_REVISION:-ea09ca5b783e3a71c3d71a131235d0fa053ab900}
CARDANO_LEDGER_REVISION=${CARDANO_LEDGER_REVISION:-ee2f709102d1aeab90997d2fb402e2cfbcbba91b}
CARDANO_API_REVISION=${CARDANO_API_REVISION:-2d4e663ddc7656e85f28359e52cd0010dfc748dc}
CARDANO_NODE_REVISION=${CARDANO_NODE_REVISION:-d9ee5c7aae585c611c1f16111da100955451b998}

trap 'rm -rf "${WORK_DIR}"' EXIT

resolve_override_revision() {
	local name=$1
	local override_path=$2
	local fallback_revision=$3

	if git -C "${override_path}" rev-parse HEAD >/dev/null 2>&1; then
		git -C "${override_path}" rev-parse HEAD
		return
	fi
	if [[ -n "${fallback_revision}" ]]; then
		printf '%s\n' "${fallback_revision}"
		return
	fi

	echo "override path for ${name} is not a git checkout; set a fixed revision" >&2
	exit 1
}

stage_repo() {
	local name=$1
	local url=$2
	local revision=$3
	local override_path=$4
	# stage_repo runs in a command substitution, where errexit is off: every
	# failure below must return non-zero itself, or the caller removes
	# DEST_DIR before the bad stage surfaces.
	#
	# Each stage gets its own directory: two stages of one repository at the
	# same revision would otherwise share a path, and cp -a into an existing
	# directory nests the second tree instead of replacing the first.
	local stage_dir
	stage_dir=$(mktemp -d "${WORK_DIR}/${name}.XXXXXX") || return 1

	if [[ -n "${override_path}" ]]; then
		if [[ ! -d "${override_path}" ]]; then
			echo "override path does not exist: ${override_path}" >&2
			exit 1
		fi
		revision=$(resolve_override_revision "${name}" "${override_path}" "${revision}") || return 1
		cp -a "${override_path}" "${stage_dir}/${name}-${revision}" || return 1
		printf '%s\n' "${stage_dir}/${name}-${revision}"
		return
	fi

	if [[ -z "${revision}" ]]; then
		echo "missing fixed revision for ${name}" >&2
		exit 1
	fi

	curl -fsSL "${url}/archive/${revision}.tar.gz" | \
		tar xz -C "${stage_dir}" || return 1
	printf '%s\n' "${stage_dir}/${name}-${revision}"
}

copy_with_parents() {
	local repo_root=$1
	local repo_name=$2
	shift 2

	local repo_dest="${DEST_DIR}/${repo_name}"
	local relative_path

	mkdir -p "${repo_dest}"
	for relative_path in "$@"; do
		mkdir -p "${repo_dest}/$(dirname "${relative_path}")"
		cp "${repo_root}/${relative_path}" "${repo_dest}/${relative_path}"
	done
}

consensus_root=$(
	stage_repo \
		"ouroboros-consensus" \
		"https://github.com/IntersectMBO/ouroboros-consensus" \
		"${OUROBOROS_CONSENSUS_REVISION}" \
		"${OUROBOROS_CONSENSUS_SRC:-}"
)
ledger_root=$(
	stage_repo \
		"cardano-ledger" \
		"https://github.com/IntersectMBO/cardano-ledger" \
		"${CARDANO_LEDGER_REVISION}" \
		"${CARDANO_LEDGER_SRC:-}"
)
api_root=$(
	stage_repo \
		"cardano-api" \
		"https://github.com/IntersectMBO/cardano-api" \
		"${CARDANO_API_REVISION}" \
		"${CARDANO_API_SRC:-}"
)
node_root=$(
	stage_repo \
		"cardano-node" \
		"https://github.com/IntersectMBO/cardano-node" \
		"${CARDANO_NODE_REVISION}" \
		"${CARDANO_NODE_SRC:-}"
)

echo "Syncing curated upstream fixtures into ${DEST_DIR}"
# E34 is an independently imported corpus, not produced by the four sources.
if [[ -d "${DEST_DIR}/e34" ]]; then
	cp -a "${DEST_DIR}/e34" "${WORK_DIR}/e34"
fi
rm -rf "${DEST_DIR}"
mkdir -p "${DEST_DIR}"

if [[ -d "${WORK_DIR}/e34" ]]; then
	cp -a "${WORK_DIR}/e34" "${DEST_DIR}/e34"
fi

consensus_prefix="ouroboros-consensus-cardano/golden/cardano/CardanoNodeToNodeVersion2"
consensus_files=(
	"${consensus_prefix}/Block_Byron_EBB"
	"${consensus_prefix}/Block_Byron_regular"
	"${consensus_prefix}/Header_Byron_EBB"
	"${consensus_prefix}/Header_Byron_regular"
	"${consensus_prefix}/GenTx_Byron"
	"${consensus_prefix}/GenTxId_Byron"
)

# Upstream publishes no full Dijkstra block golden; only placeholder
# SerialisedBlock_Dijkstra, which is not imported.
for era in Shelley Allegra Mary Alonzo Babbage Conway Dijkstra; do
	if [[ "${era}" != "Dijkstra" ]]; then
		consensus_files+=("${consensus_prefix}/Block_${era}")
	fi
	consensus_files+=(
		"${consensus_prefix}/Header_${era}"
		"${consensus_prefix}/GenTx_${era}"
		"${consensus_prefix}/GenTxId_${era}"
	)
done

copy_with_parents "${consensus_root}" "ouroboros-consensus" \
	"${consensus_files[@]}"

ledger_files=(
	"eras/byron/ledger/impl/golden/cbor/ssc/CommitmentsMap"
	"eras/byron/ledger/impl/golden/cbor/ssc/OpeningsMap"
	"eras/byron/ledger/impl/golden/cbor/ssc/SharesMap"
	"eras/byron/ledger/impl/golden/cbor/ssc/VssCertificatesMap"
	"eras/shelley/impl/golden/pparams.json"
	"eras/shelley/impl/golden/pparams-update.json"
	"eras/alonzo/test-suite/golden/block.cbor"
	"eras/alonzo/test-suite/golden/block-node-issue-4228.cbor"
	"eras/alonzo/test-suite/golden/mainnet-alonzo-genesis.json"
	"eras/alonzo/impl/golden/tx.cbor"
)

for era in alonzo babbage conway dijkstra; do
	ledger_files+=(
		"eras/${era}/impl/golden/pparams.json"
		"eras/${era}/impl/golden/pparams-update.json"
		"eras/${era}/impl/golden/translations.cbor"
	)
done

ledger_files+=(
	"eras/dijkstra/impl/golden/tx.cbor"
	"eras/dijkstra/impl/golden/dijkstra-genesis.json"
)

# Every Dijkstra state-query result golden, as CBOR and as JSON.
for query_dir in cbor json; do
	while IFS= read -r query_file; do
		ledger_files+=("${query_file}")
	done < <(
		cd "${ledger_root}" &&
			find "libs/cardano-ledger-api/golden/dijkstra/${query_dir}" \
				-type f -name 'query*' | LC_ALL=C sort
	)
done

copy_with_parents "${ledger_root}" "cardano-ledger" "${ledger_files[@]}"

api_files=(
	"cardano-api/test/cardano-api-golden/files/Script/PlutusScriptV1/alwayssucceeds.bin"
	"cardano-api/test/cardano-api-golden/files/Script/PlutusScriptV1/alwayssucceeds.txt"
	"cardano-api/test/cardano-api-golden/files/LegacyProtocolParameters.json"
	"cardano-api/test/cardano-api-golden/files/ShelleyGenesis.json"
	"cardano-api/test/cardano-api-golden/files/tx-canonical.json"
	"cardano-api/test/cardano-api-test/files/input/gov-anchor-data/invalid-drep-metadata.jsonld"
	"cardano-api/test/cardano-api-test/files/input/gov-anchor-data/no-confidence.jsonld"
	"cardano-api/test/cardano-api-test/files/input/gov-anchor-data/valid-drep-metadata.jsonld"
	"cardano-api/test/cardano-api-test/files/input/protocol-parameters/conway.json"
)

copy_with_parents "${api_root}" "cardano-api" "${api_files[@]}"

node_files=(
	"cardano-testnet/files/data/alonzo/genesis.alonzo.spec.json"
	"cardano-testnet/files/data/conway/genesis.conway.spec.json"
)

copy_with_parents "${node_root}" "cardano-node" "${node_files[@]}"

manifest_tmp=$(mktemp "${WORK_DIR}/manifest.XXXXXX")
(
	cd "${DEST_DIR}"
	# Byte order, so the committed manifest does not depend on the caller's locale.
	find . -type f ! -name 'manifest.txt' | LC_ALL=C sort > "${manifest_tmp}"
)
mv "${manifest_tmp}" "${DEST_DIR}/manifest.txt"

echo "Fixture sync complete. Files written to ${DEST_DIR}"
