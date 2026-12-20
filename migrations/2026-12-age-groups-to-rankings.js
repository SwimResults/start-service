// One-time migration: copies the age groups of old meetings (meeting-service, `meeting.age_group`, deprecated) to
// rankings (`start.ranking`), so GET /start/meet/:m/event/:e/results works for meetings imported before June 2026.
//
// Dry run (default, writes nothing):
//   docker run --rm -it -v "$PWD/migrations:/m:ro" mongo:7 \
//     mongosh "mongodb://root@<host>:<port>/?authSource=admin" -p --quiet --file /m/2026-12-age-groups-to-rankings.js
// Write:            add `-e APPLY=1` after `--rm -it`
// Only some meets:  add `-e MEETINGS=IESC25,MDM25`
// Other databases:  MEETING_DB (default meeting), START_DB (default start)
//
// - Meetings that already have rankings from an import are skipped completely.
// - Rankings keep the _id of their age group and existing ones are never changed, so it can be run again.
// - Old groups have min_age = oldest birth year ("2000 und älter" = 0/2000), rankings have min_age = youngest
//   (2000/0). The younger year becomes min_age, whatever the order was; 0 stays open (older).
// - Groups without a usable year ("120+" relays, "offene Klasse" 0/0) become is_year = false: /results leaves them
//   out, as before. With is_year they would get every birth year.
// - age_group is only read.
//
// Undo, only before anything is re-imported into these meetings (a re-import stores places for these rankings):
//   const ids = db.getSiblingDB("meeting").age_group.distinct("_id");
//   db.getSiblingDB("start").ranking.deleteMany({_id: {$in: ids}});

const apply = process.env.APPLY === "1";
const only = (process.env.MEETINGS || "").split(",").map((m) => m.trim()).filter(Boolean);
const ageGroups = db.getSiblingDB(process.env.MEETING_DB || "meeting").getCollection("age_group");
const rankings = db.getSiblingDB(process.env.START_DB || "start").getCollection("ranking");

// birth year, 0 = open, null = not a year ("120+")
function parseYear(value) {
  const s = String(value ?? "").trim();
  if (s === "") return 0;
  if (!/^-?\d+$/.test(s)) return null;
  const year = Number(s);
  if (year <= 0) return 0;
  return year >= 1900 && year <= 2100 ? year : null;
}

// same names as DeriveRankingName in service/ranking_service.go; max_age = 0 is the only open side here
function deriveName(youngest, oldest) {
  if (youngest === oldest) return `Jahrgang ${youngest}`;
  if (oldest === 0) return `Jahrgang ${youngest} und älter`;
  return `Jahrgänge ${oldest}–${youngest}`;
}

function toRanking(group, now) {
  const a = parseYear(group.min_age);
  const b = parseYear(group.max_age);
  const usable = !!group.is_year && a !== null && b !== null && Math.max(a, b) > 0;

  const ranking = { _id: group._id, meeting: group.meeting, event: group.event };
  if (group.gender) ranking.gender = group.gender;

  if (usable) {
    const youngest = Math.max(a, b);
    const oldest = Math.min(a, b);
    ranking.min_age = String(youngest);
    ranking.max_age = String(oldest);
    ranking.ages = [];
    for (let year = oldest || 1900; year <= youngest; year++) ranking.ages.push(year); // as SetAgesForRanking
    ranking.is_year = true;
    ranking.name = group.name || deriveName(youngest, oldest);
  } else {
    if (group.min_age) ranking.min_age = group.min_age;
    if (group.max_age) ranking.max_age = group.max_age;
    if (group.name) ranking.name = group.name;
  }

  ranking.added_at = group.added_at || now;
  ranking.updated_at = now;
  return ranking;
}

function label(group) {
  return `event ${group.event} "${group.name || ""}" (${group.min_age}/${group.max_age})`;
}

function main() {
  print(apply ? "APPLY: writing rankings" : "DRY RUN: nothing is written (APPLY=1 to write)");

  const all = ageGroups.distinct("meeting").filter(Boolean).sort();
  const unknown = only.filter((m) => !all.includes(m));
  if (unknown.length) throw new Error(`no age groups for: ${unknown.join(", ")}`);

  const now = new Date();
  const total = { meetings: 0, skipped: 0, toCreate: 0, created: 0, existing: 0, noYear: 0 };

  for (const meeting of only.length ? only : all) {
    const groups = ageGroups.find({ meeting }).sort({ event: 1, _id: 1 }).toArray();
    const ids = groups.map((g) => g._id);

    const imported = rankings.countDocuments({ meeting, _id: { $nin: ids } });
    if (imported > 0) {
      print(`${meeting}: SKIPPED, has ${imported} imported rankings`);
      total.skipped++;
      continue;
    }

    const existing = new Set(rankings.find({ _id: { $in: ids } }, { _id: 1 }).toArray().map((r) => r._id.toString()));
    const missing = groups.filter((g) => !existing.has(g._id.toString()));
    const converted = missing.map((g) => toRanking(g, now));

    const notes = [];
    missing.forEach((group, i) => {
      const ranking = converted[i];
      if (!ranking.is_year) {
        total.noYear++;
        notes.push(`no usable year, not shown in results: ${label(group)}`);
      } else if ([...new Set(group.ages || [])].join() !== ranking.ages.join()) {
        notes.push(`CHECK, years differ from the old group: ${label(group)}`);
      }
    });

    let created = 0;
    if (apply && converted.length) {
      const ops = converted.map((r) => {
        const { _id, ...fields } = r;
        return { updateOne: { filter: { _id }, update: { $setOnInsert: fields }, upsert: true } };
      });
      created = rankings.bulkWrite(ops, { ordered: false }).upsertedCount;
    }

    total.meetings++;
    total.toCreate += converted.length;
    total.created += created;
    total.existing += existing.size;
    print(`${meeting}: ${groups.length} age groups, ${existing.size} already migrated, ` +
      (apply ? `${created} created` : `${converted.length} to create`));
    const sample = converted.find((r) => r.is_year && r.min_age !== r.max_age);
    if (sample) {
      const group = missing.find((g) => g._id.equals(sample._id));
      print(`    e.g. ${label(group)} -> "${sample.name}" (${sample.min_age}/${sample.max_age})`);
    }
    notes.forEach((n) => print(`    ${n}`));
  }

  print(`\n${total.meetings} meetings, ${total.skipped} skipped, ${total.existing} rankings already migrated, ` +
    (apply ? `${total.created} created` : `${total.toCreate} to create`) + `, ${total.noYear} without usable year`);
}

main();
