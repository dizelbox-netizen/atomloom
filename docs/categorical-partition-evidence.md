# Categorical feature partition evidence
Four pure records diagnostics read shared rows (0–256 closed
{id,partition,features,label}, unique ids), partitions (2–16 distinct labels),
feature_names (1–32 distinct labels) and exact equal-length ordered feature
arrays. Labels/ids/feature names/partition names nonempty strings, literal
categories may be empty; each ≤256 UTF-8 bytes, U+FFFD rejected. Input/output
1 MiB; ≤4096 output rows, no truncation. Cancellation and strict caps.
No numeric interpretation, feature weighting, training, prediction, causal
or model quality claims. Partition assignments and labels caller-supplied.

- records.audit_cross_partition_signature_overlap: exact full feature vector
  duplicates in two or more partitions. Output one record per signature in
  first occurrence order, features plus partitions (roster order), each with
  ids in input order. No statement that different ids are the same real entity.
- records.audit_cross_partition_hamming_signatures_int: additional int64
  max_distance 0..feature count; cross-partition unordered row pairs only,
  original input pair order; left/right id/partition, distance (number
  of unequal literal features), different_features in feature order,
  same_label. Threshold is caller-supplied, not learned or calibrated.
- records.audit_partition_feature_support_gaps: additional reference_partition
  in roster; output each target-only categorical value by feature order,
  target roster order, category ascending bytes, with target_count and
  reference/target names. Empty reference yields all target categories.
  Does not infer unseen population categories or distribution shift significance.
- records.project_partition_nearest_label_evidence_int: same explicit
  reference_partition; each target row in input order, nearest reference
  Hamming distance (null when none), all nearest_ids in input order,
  label_evidence sorted literal labels with counts, unanimous only when
  one distinct nearest label exists. No selected prediction, model validation
  or assumption that nearby records are independent or represent one entity.

See [synthetic example and checker](../examples/data-transform-wave49/README.md).
