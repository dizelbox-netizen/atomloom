package std_test

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/jpeg"
	"math"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// Exercise every operation through the exported surface, including all overloads.
func TestCatalog(t *testing.T) {
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	values := map[al.Kind]any{al.String: "id", al.Int: int64(1), al.Bool: true, al.Money: al.Inputs{"currency": "USD", "minor": int64(100)}, al.Array: []any{"id"}, al.Object: al.Inputs{"id": "a"}, al.Records: []any{al.Inputs{"id": "a", "n": int64(1), "at": int64(1), "received": int64(1)}}, al.Null: nil}
	for _, spec := range c.Atoms.Catalog() {
		t.Run(spec.Name, func(t *testing.T) {
			in := al.Inputs{}
			for name, k := range spec.Inputs {
				in[name] = values[k]
			}
			if strings.HasPrefix(spec.Name, "object.get_") {
				in["object"] = al.Inputs{"id": values[spec.Output]}
			}
			if strings.HasPrefix(spec.Name, "civil.") {
				for _, field := range []string{"date", "start", "end"} {
					if _, ok := in[field]; ok {
						in[field] = "2024-03-29"
					}
				}
				if _, ok := in["holidays"]; ok {
					in["holidays"] = []any{}
				}
			}
			switch spec.Name {
			case "epub.spine_members":
				in["container"], in["package"] = `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="Content/Package/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`, `<package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata/><manifest><item id="aside" href="extras.xhtml" media-type="application/xhtml+xml"/><item id="begin" href="text/01.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="begin"/><itemref idref="aside" linear="no"/></spine></package>`
			case "odf.direct_text_paragraphs":
				in["text"] = `<o:document-content o:version="1.3" xmlns:o="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:t="urn:oasis:names:tc:opendocument:xmlns:text:1.0"><o:body><o:text><t:p>Review</t:p></o:text></o:body></o:document-content>`
			case "geo.classify_areas_e6":
				in["areas"] = []any{al.Inputs{"id": "sample", "outer": []any{al.Inputs{"lon_e6": int64(0), "lat_e6": int64(0)}, al.Inputs{"lon_e6": int64(5), "lat_e6": int64(0)}, al.Inputs{"lon_e6": int64(0), "lat_e6": int64(5)}}, "holes": []any{}}}
				in["rows"] = []any{al.Inputs{"lon_e6": int64(1), "lat_e6": int64(1)}}
			case "audio.wav_pcm16_quiet_runs":
				in["data"], in["threshold_abs"], in["min_frames"] = "UklGRiYAAABXQVZFZm10IBAAAAABAAEAQB8AAIA+AAACABAAZGF0YQIAAAAAAA==", int64(0), int64(1)
			case "audio.wav_pcm16_stereo_balance_windows":
				in["data"], in["window_frames"] = "UklGRigAAABXQVZFZm10IBAAAAABAAIAgLsAAADuAgAEABAAZGF0YQQAAAAAAAAA", int64(1)
			case "audio.wav_pcm16_window_levels":
				in["data"], in["window_frames"] = "UklGRiYAAABXQVZFZm10IBAAAAABAAEAQB8AAIA+AAACABAAZGF0YQIAAAAAAA==", int64(1)
			case "audio.wav_pcm16_info", "audio.wav_pcm16_clip", "audio.wav_pcm16_mono_summary":
				in["data"] = "UklGRiYAAABXQVZFZm10IBAAAAABAAEAQB8AAIA+AAACABAAZGF0YQIAAAAAAA=="
				if spec.Name == "audio.wav_pcm16_clip" {
					in["start_frame"], in["end_frame"] = int64(0), int64(1)
				}
			case "worksheet.encode_xlsx_typed":
				in["sheet"], in["columns"] = "Audit", []any{al.Inputs{"name": "quantity", "kind": "int64"}}
				in["rows"] = []any{al.Inputs{"quantity": int64(0)}}
			case "worksheet.encode_xlsx_text":
				in["sheet"], in["columns"] = "Audit", []any{"id"}
				in["rows"] = []any{al.Inputs{"id": "0007"}}
			case "wordml.encode_docx_text":
				in["paragraphs"] = []any{"Review", ""}
			case "chart.svg_points_int":
				in["rows"] = []any{al.Inputs{"at": int64(5), "n": int64(-2)}, al.Inputs{"at": int64(20), "n": int64(7)}}
				in["time"], in["value"] = "at", "n"
				in["time_label"], in["value_label"] = "Capture tick", "Reading"
				in["width"], in["height"], in["title"] = int64(640), int64(240), "Observed readings"
			case "chart.svg_bar_int", "chart.bar_layout_int":
				in["label"], in["value"], in["title"] = "label", "n", "Sample"
				in["width"], in["height"] = int64(640), int64(180)
				in["rows"] = []any{al.Inputs{"label": "row", "n": int64(-8)}}
			case "wordml.direct_body_paragraphs":
				in["text"] = `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Review</w:t></w:r></w:p></w:body></w:document>`
			case "plist.decode_xml_dict":
				in["text"] = `<plist version="1.0"><dict><key>ready</key><false/></dict></plist>`
			case "ini.decode_literal":
				in["text"] = "[display]\nlabel=Дом\n"
			case "ini.encode_literal":
				in["entries"] = []any{al.Inputs{"section": "display", "key": "label", "value": "Дом"}}
			case "sql.sqlite_index_projection":
				in["indexes"] = []any{al.Inputs{"table": "t", "name": "ix", "seq": int64(0), "unique": int64(0), "origin": "c", "partial": int64(0), "column_count": int64(1)}}
				in["columns"] = []any{al.Inputs{"table": "t", "index": "ix", "seqno": int64(0), "cid": int64(0), "name": "label", "desc": int64(0), "coll": "BINARY", "key": int64(1)}}
			case "sql.sqlite_foreign_key_projection":
				in["rows"] = []any{al.Inputs{"child": "example_child", "id": int64(0), "seq": int64(0), "parent": "example_parent", "from": "owner", "to": "id", "on_update": "NO ACTION", "on_delete": "NO ACTION", "match": "NONE"}}
			case "sql.sqlite_schema_projection":
				in["rows"] = []any{al.Inputs{"table": "demo", "cid": int64(0), "name": "id", "type": "INTEGER", "notnull": int64(0), "dflt_value": nil, "pk": int64(1), "hidden": int64(0)}}
			case "sql.sqlite_guarded_update_plan":
				in["table"], in["key"] = "order", al.Inputs{"id": int64(5)}
				in["expected"], in["replace"] = al.Inputs{"ready": false}, al.Inputs{"ready": true}
			case "sql.sqlite_select_plan":
				in["where"], in["order"] = []any{}, []any{}
				in["offset"] = int64(0)
			case "sql.sqlite_insert_plan":
				in["rows"] = []any{al.Inputs{"id": int64(1)}}
			case "image.diff_png_rgba8", "image.diff_mask_png_rgba8":
				in["before"] = "iVBORw0KGgoAAAANSUhEUgAAAAIAAAABCAYAAAD0In+KAAAAC0lEQVR4nGNggAIAAAkAAftSuKkAAAAASUVORK5CYII="
				in["after"] = in["before"]
			case "image.netpbm_to_png":
				in["data"] = "UDUKMSAxCjI1NQoK"
			case "image.png_alpha_bounds", "image.pad_png_transparent":
				in["data"] = "iVBORw0KGgoAAAANSUhEUgAAAAMAAAACCAAAAAC4HznGAAAAEElEQVR4nGMQVDJmcAlNAwAEJgFmfKHNVQAAAABJRU5ErkJggg=="
				if spec.Name == "image.png_alpha_bounds" {
					in["min_alpha_u16"] = int64(1)
				} else {
					in["left"], in["top"], in["right"], in["bottom"] = int64(1), int64(2), int64(0), int64(0)
				}
			case "image.crop_png":
				in["data"] = "iVBORw0KGgoAAAANSUhEUgAAAAMAAAACCAAAAAC4HznGAAAAEElEQVR4nGMQVDJmcAlNAwAEJgFmfKHNVQAAAABJRU5ErkJggg=="
				in["x"], in["y"], in["width"], in["height"] = int64(1), int64(0), int64(2), int64(2)
			case "image.tile_png":
				in["columns"] = int64(1)
				in["tiles"] = []any{"iVBORw0KGgoAAAANSUhEUgAAAAMAAAACCAAAAAC4HznGAAAAEElEQVR4nGMQVDJmcAlNAwAEJgFmfKHNVQAAAABJRU5ErkJggg=="}
			case "image.rotate_png":
				in["clockwise_degrees"] = int64(90)
				in["data"] = "iVBORw0KGgoAAAANSUhEUgAAAAMAAAACCAAAAAC4HznGAAAAEElEQVR4nGMQVDJmcAlNAwAEJgFmfKHNVQAAAABJRU5ErkJggg=="
			case "image.jpeg_orientation", "image.jpeg_thumbnail_png", "image.jpeg_oriented_png":
				var jpegBytes bytes.Buffer
				if err := jpeg.Encode(&jpegBytes, image.NewRGBA(image.Rect(0, 0, 7, 3)), nil); err != nil {
					t.Fatal(err)
				}
				in["data"] = base64.StdEncoding.EncodeToString(jpegBytes.Bytes())
				if spec.Name == "image.jpeg_thumbnail_png" {
					in["box_width"], in["box_height"] = int64(16), int64(16)
				}
			case "git.decode_numstat_z":
				in["data"] = "MQkyCWZpbGUudHh0AA=="
			case "git.decode_status_v1_z":
				in["data"] = "Pz8gZm9vAA=="
			case "image.raster_header", "image.resize_png_contain":
				in["data"] = "iVBORw0KGgoAAAANSUhEUgAAAAMAAAACCAAAAAC4HznGAAAAEElEQVR4nGMQVDJmcAlNAwAEJgFmfKHNVQAAAABJRU5ErkJggg=="
			case "quality.declared_field_changes":
				in["before"], in["after"] = al.Inputs{}, al.Inputs{"new": al.Inputs{"kind": "int64", "required": true}}
			case "quality.column_text_profile":
				in["columns"] = []any{"id"}
			case "metrics.trailing_time_stats_int":
				in["samples"] = []any{al.Inputs{"at": int64(1), "value": int64(2)}}
			case "time.event_gaps", "time.session_windows":
				in["ticks"] = []any{int64(0), int64(1), int64(3)}
			case "records.where_bool":
				in["field"] = "ready"
				in["rows"] = []any{al.Inputs{"ready": true}}
			case "records.pareto_frontier_int":
				in["objectives"] = al.Inputs{"n": "min"}
			case "civil.resolve_wall_minutes":
				in["dates"], in["minute_of_day"] = []any{"1970-01-01"}, int64(0)
				in["utc_offsets"] = []any{al.Inputs{"start_utc_minute": int64(-1440), "end_utc_minute": int64(1441), "offset_minutes": int64(0)}}
			case "civil.recurrence_dates":
				in["dtstart"], in["window_start"], in["window_end"] = "2024-02-29", "2024-02-29", "2024-03-02"
				in["schedule"] = al.Inputs{"frequency": "DAILY", "interval": int64(1), "count": int64(2)}
				in["exclude"] = []any{}
			case "civil.work_calendar_add":
				in["date"], in["days"] = "2024-04-01", int64(1)
				in["workweek"] = []any{int64(1), int64(2)}
				in["overrides"] = []any{}
			case "civil.work_calendar_count", "civil.work_calendar_profile":
				in["start"], in["end"] = "2024-04-01", "2024-04-03"
				in["workweek"] = []any{int64(1), int64(2)}
				in["overrides"] = []any{al.Inputs{"date": "2024-04-01", "working": false}}
			case "civil.from_iso_week":
				in["year"], in["week"], in["weekday"] = int64(2020), int64(53), int64(5)
			case "civil.from_ordinal_day":
				in["year"], in["day"] = int64(2024), int64(366)
			case "civil.date_range":
				in["start"], in["end"], in["step"] = "2024-02-28", "2024-03-02", int64(1)
			case "graph.bipartite_match_min_cost":
				in["left"], in["right"] = []any{"job"}, []any{"slot"}
				in["edges"] = []any{al.Inputs{"left": "job", "right": "slot", "cost": int64(1)}}
			case "graph.bipartite_match":
				in["left"], in["right"] = []any{"job"}, []any{"slot"}
				in["edges"] = []any{al.Inputs{"left": "job", "right": "slot"}}
			case "graph.ready_after":
				in["nodes"] = []any{al.Inputs{"id": "a", "duration": int64(1)}}
				in["edges"], in["completed"] = []any{}, []any{}
			case "graph.check_schedule_int":
				in["nodes"] = []any{al.Inputs{"id": "a", "duration": int64(1)}}
				in["edges"] = []any{}
				in["slots"] = int64(1)
				in["intervals"] = []any{al.Inputs{"id": "a", "slot": int64(1), "start": int64(0), "end": int64(1)}}
			case "graph.list_schedule_int":
				in["nodes"] = []any{al.Inputs{"id": "a", "duration": int64(2)}, al.Inputs{"id": "b", "duration": int64(1)}}
				in["edges"] = []any{al.Inputs{"from": "a", "to": "b"}}
				in["slots"] = int64(2)
			case "graph.dag_path_summary_hops", "graph.required_path_nodes", "graph.shortest_path_hops":
				in["nodes"] = []any{al.Inputs{"id": "a", "duration": int64(0)}, al.Inputs{"id": "b", "duration": int64(0)}}
				in["edges"] = []any{al.Inputs{"from": "a", "to": "b"}}
				in["start"], in["target"] = "a", "b"
			case "graph.ready_batches", "graph.critical_path_int", "graph.reachable", "graph.strong_components", "graph.cycle_impact", "graph.critical_slack_int", "graph.transitive_redundancies":
				in["nodes"] = []any{al.Inputs{"id": "a", "duration": int64(1)}, al.Inputs{"id": "b", "duration": int64(2)}}
				in["edges"] = []any{al.Inputs{"from": "a", "to": "b"}}
				if _, ok := in["start"]; ok {
					in["start"] = "a"
				}
			case "array.matrix_shape", "array.matrix_transpose", "array.matrix_columns":
				in["rows"] = []any{[]any{int64(7), nil}, []any{int64(8), true}}
				if _, ok := in["columns"]; ok {
					in["columns"] = []any{int64(1), int64(0)}
				}
			case "array.splice_apply", "array.splice_invert":
				const emptyArrayPin = "4f53cda18c2baa0c0354bb5f9a3ecbe5ed12ab4d8e11ba873c2f11161202b945"
				in["patch"] = al.Inputs{"index": int64(0), "remove": []any{}, "insert": []any{}, "before_sha256": emptyArrayPin, "after_sha256": emptyArrayPin}
				if _, ok := in["base"]; ok {
					in["base"] = []any{}
				}
			case "records.where_pointer_regex", "records.collect_pointer_strings":
				in["rows"], in["pointer"] = []any{al.Inputs{"href": "test"}}, "/href"
				if _, ok := in["pattern"]; ok {
					in["pattern"] = "^test$"
				}
			case "array.last_string_or":
				in["items"] = []any{"last"}
			case "records.align_left_by":
				in["rows"], in["lookup"] = []any{al.Inputs{"id": "a"}}, []any{al.Inputs{"id": "a"}}
				in["key"], in["row_field"], in["lookup_field"] = "id", "one", "two"
			case "records.where_fields_differ":
				in["rows"] = []any{al.Inputs{"one": nil, "two": "x"}}
				in["first"], in["second"] = "one", "two"
			case "geo.decode_points_geojson_e6":
				in["text"] = `{"type":"FeatureCollection","features":[]}`
			case "geo.encode_points_geojson_e6":
				in["rows"] = []any{al.Inputs{"id": "sample", "lon_e6": int64(1), "lat_e6": int64(2), "properties": nil}}
			case "geo.decode_polygon_geojson_e6":
				in["text"] = `{"type":"Polygon","coordinates":[[[0,0],[1,0],[0,1],[0,0]]]}`
			case "geo.encode_polygon_geojson_e6":
				in["polygon"] = []any{al.Inputs{"lon_e6": int64(0), "lat_e6": int64(0)}, al.Inputs{"lon_e6": int64(1), "lat_e6": int64(0)}, al.Inputs{"lon_e6": int64(0), "lat_e6": int64(1)}}
			case "geo.great_circle_m_e6":
				in["first"] = al.Inputs{"lon_e6": int64(0), "lat_e6": int64(0)}
				in["second"] = al.Inputs{"lon_e6": int64(1000000), "lat_e6": int64(0)}
			case "geo.cross_source_pairs_e6":
				in["rows"] = []any{}
			case "records.audit_source_agreement":
				in["key_field"], in["source_field"], in["value_field"], in["kind"] = "id", "source", "amount", "int64"
				in["sources"] = []any{"left", "right"}
				in["rows"] = []any{
					al.Inputs{"id": "example", "source": "left", "amount": int64(1)},
					al.Inputs{"id": "example", "source": "right", "amount": int64(2)},
				}
			case "records.scoped_presence":
				in["scope_field"], in["key_field"] = "source", "id"
				in["before"] = []any{al.Inputs{"source": "demo", "id": "1"}}
				in["observed"] = []any{}
				in["coverage"] = []any{al.Inputs{"scope": "demo", "complete": true}}
			case "archive.zip_create_bytes":
				in["entries"] = []any{al.Inputs{"name": "report.bin", "data": "AP8="}}
			case "archive.zip_create_text":
				in["entries"] = []any{al.Inputs{"name": "demo.txt", "text": "demo"}}
			case "trace.span_wall_time_int":
				in["spans"] = []any{al.Inputs{"trace_id": "sample", "span_id": "root", "parent_id": nil, "start": int64(0), "end": int64(1)}}
			case "trace.decode_tracestate":
				in["value"] = "gateway=ready,1@worker=opaque"
			case "trace.decode_traceparent":
				in["value"] = "00-01000000000000000000000000000042-0100000000000043-01"
			case "sse.encode":
				in["rows"] = []any{al.Inputs{"event": "inventory", "data": "ready", "last_event_id": "local-1"}}
			case "sse.decode":
				in["text"] = "event: stocktake\ndata: exact\n\n"
			case "logs.decode_syslog":
				in["text"] = "<134>1 2028-02-29T23:59:00Z node.invalid bench - READY - complete"
			case "metrics.prometheus_text_samples":
				in["text"] = "room_temperature_celsius{site=\"demo\"} 21.50\n"
			case "metrics.paired_order_agreement_int":
				in["rows"] = []any{al.Inputs{"left": int64(1), "right": int64(4)}, al.Inputs{"left": int64(2), "right": int64(5)}}
			case "metrics.compare_aligned_lags_int":
				in["left"] = []any{al.Inputs{"at": int64(4), "value": int64(-3)}}
				in["right"] = []any{al.Inputs{"at": int64(5), "value": int64(2)}}
				in["lags"] = []any{int64(1), int64(0)}
			case "metrics.counter_intervals_int":
				in["samples"] = []any{
					al.Inputs{"series": "meter", "at": int64(0), "generation": int64(0), "value": int64(7)},
					al.Inputs{"series": "meter", "at": int64(1), "generation": int64(0), "value": int64(9)},
				}
				in["max_gap"] = int64(1)
			case "metrics.hysteresis_events_int":
				in["samples"] = []any{al.Inputs{"at": int64(0), "value": int64(10)}}
				in["enter_threshold"], in["exit_threshold"] = int64(10), int64(4)
				in["enter_count"], in["exit_count"], in["max_interval"] = int64(1), int64(1), int64(2)
			case "metrics.cusum_first_signal_int":
				in["samples"] = []any{al.Inputs{"at": int64(1), "value": int64(11)}}
				in["target"], in["allowance"], in["threshold"] = int64(10), int64(0), int64(1)
			case "metrics.weighted_rank_int":
				in["samples"], in["queries"] = []any{al.Inputs{"value": int64(6), "weight": int64(2)}}, []any{int64(6)}
			case "metrics.bucket_regular_int", "metrics.bucket_regular_edges_int":
				in["start"], in["end"], in["step"], in["width"] = int64(0), int64(2), int64(1), int64(2)
				in["samples"] = []any{al.Inputs{"time": int64(0), "value": int64(5)}}
			case "xml.import_records":
				in["root"], in["row"], in["columns"], in["schema"], in["text"] = "items", "item", []any{"id"}, al.Inputs{"id": "int64"}, "<items><item><id>1</id></item></items>"
			case "xml.export_records":
				in["root"], in["row"], in["columns"], in["schema"], in["rows"] = "items", "item", []any{"id"}, al.Inputs{"id": "int64"}, []any{al.Inputs{"id": int64(1)}}
			case "contact.encode_vcard":
				in["contacts"] = []any{al.Inputs{"uid": "synthetic", "formatted_name": "Fixture Card", "name": nil, "emails": []any{}, "phones": []any{}}}
			case "contact.decode_vcard":
				in["text"] = "BEGIN:VCARD\nVERSION:4.0\nUID;VALUE=text:synthetic\nFN:Fixture Card\nEND:VCARD\n"
			case "calendar.encode_ics":
				in["events"], in["dtstamp"] = []any{}, "2028-01-01T00:00:00Z"
			case "calendar.decode_ics_freebusy":
				in["text"] = "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:Local Example\nBEGIN:VFREEBUSY\nUID:busy-example\nDTSTAMP:20260101T000000Z\nFREEBUSY:20260101T100000Z/20260101T110000Z\nEND:VFREEBUSY\nEND:VCALENDAR"
			case "calendar.decode_ics":
				in["text"] = "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//AtomLoom//Demo//EN\nEND:VCALENDAR\n"
			case "encoding.utf16_encode":
				in["text"], in["endian"], in["bom"] = "A", "little", "emit"
			case "encoding.windows1251_decode":
				in["data"] = "qLg=" // Ёё
			case "encoding.utf16_decode":
				in["data"], in["endian"], in["bom"] = "//5BAA==", "little", "require"
			case "records.observation_history":
				in["subjects"] = []any{al.Inputs{"scope": "demo", "id": "a"}}
				in["reports"] = []any{al.Inputs{"scope": "demo", "at": int64(1), "complete": false, "seen": []any{"a"}}}
			case "records.snapshot_field_changes":
				in["changes"], in["fields"] = []any{al.Inputs{"id": "sample", "before": al.Inputs{"price": int64(1)}, "after": al.Inputs{"price": int64(2)}}}, []any{"price"}
			case "records.snapshot_field_summary":
				in["changes"], in["fields"] = []any{al.Inputs{"id": "k", "before": nil, "after": al.Inputs{"id": "k"}}}, []any{"note"}
			case "records.snapshot_diff":
				in["before"] = []any{}
				in["after"] = []any{al.Inputs{"id": "a"}}
			case "records.audit_sequence_reconciliation":
				in["left"] = []any{al.Inputs{"sequence": int64(0), "payload": "old"}}
				in["right"] = []any{al.Inputs{"sequence": int64(0), "payload": "new"}}
				in["first"], in["last"], in["witness_limit"] = int64(0), int64(1), int64(1)
			case "records.audit_rollforward_int":
				in["opening"] = []any{al.Inputs{"key": "sensor", "balance": int64(1)}}
				in["movements"] = []any{al.Inputs{"id": "change", "key": "sensor", "delta": int64(2)}}
				in["closing"] = []any{al.Inputs{"key": "sensor", "balance": int64(3)}}
			case "records.join_asof":
				in["left"] = []any{al.Inputs{"t": int64(8)}}
				in["right"] = []any{al.Inputs{"observed": int64(7), "name": "sample"}}
				in["left_time"], in["right_time"], in["tolerance"] = "t", "observed", int64(1)
			case "metrics.binary_score_curve_int", "metrics.binary_score_auc_int":
				in["rows"] = []any{al.Inputs{"score": int64(3), "actual": true}, al.Inputs{"score": int64(1), "actual": false}}
			case "metrics.classification_confusion":
				in["classes"], in["rows"] = []any{"pass", "review"}, []any{al.Inputs{"actual": "pass", "predicted": "review"}}
			case "metrics.kaplan_meier_int":
				in["observations"] = []any{al.Inputs{"id": "sample", "tick": int64(1), "event": true}}
			case "metrics.paired_error_int":
				in["rows"] = []any{al.Inputs{"actual": int64(8), "wanted": int64(7)}}
				in["actual"], in["expected"], in["tolerance"] = "actual", "wanted", int64(1)
			case "text.line_diff":
				in["before"], in["after"] = "old\n", "new\n"
			case "mail.encode_plain_report_eml":
				in["subject"], in["body"] = "Review", "Summary\n"
			case "mail.multipart_inventory":
				in["message"] = "Content-Type: multipart/mixed; boundary=sample\n\n--sample\nContent-Type: text/plain\n\nhello\n--sample--\n"
			case "mail.decode_plain_text_body":
				in["message"] = "Content-Type: text/plain; charset=UTF-8\n\nlocal plain fixture"
			case "mail.header_values", "mail.declared_media_type":
				in["message"] = "Subject: synthetic\nContent-Type: text/plain\n\nignored body"
				if _, ok := in["names"]; ok {
					in["names"] = []any{"subject"}
				}
			case "json.validate_structure":
				in["text"] = "17"
				in["schema"] = al.Inputs{"type": "int64"}
			case "json.apply_checked_changes":
				in["changes"] = []any{}
			case "records.sequence_dedup", "records.sequence_gaps":
				in["rows"] = []any{al.Inputs{"seq": int64(1)}}
				in["field"], in["first"], in["last"] = "seq", int64(0), int64(3)
			case "state.compare_segments":
				in["actual"] = []any{al.Inputs{"start": int64(0), "end": int64(1), "state": "run"}}
				in["expected"] = []any{al.Inputs{"start": int64(0), "end": int64(1), "state": "idle"}}
			case "state.segments", "state.dwell_durations", "state.transition_violations":
				in["start"], in["end"], in["initial"] = int64(0), int64(10), "idle"
				in["events"] = []any{al.Inputs{"time": int64(2), "state": "run"}}
				if _, ok := in["allowed"]; ok {
					in["allowed"] = []any{al.Inputs{"from": "idle", "to": "run"}}
				}
			case "metrics.freshness_profile_int", "metrics.freshness_summary":
				in["start"], in["end"], in["max_age"] = int64(0), int64(12), int64(3)
				in["samples"] = []any{al.Inputs{"time": int64(2), "value": int64(666)}}
			case "time.scheduled_capacity_profile", "time.scheduled_capacity_totals":
				in["window"] = al.Inputs{"start": int64(0), "end": int64(10)}
				in["demands"] = []any{al.Inputs{"start": int64(0), "end": int64(3), "units": int64(2)}}
				in["overrides"] = []any{al.Inputs{"start": int64(1), "end": int64(2), "capacity": int64(3)}}
			case "time.weighted_overlap_profile", "time.capacity_violations":
				in["window"] = al.Inputs{"start": int64(0), "end": int64(10)}
				in["demands"] = []any{al.Inputs{"start": int64(-3), "end": int64(3), "units": int64(2)}}
			case "parcel.billable_weight_g":
				in["rounding"] = "up"
			case "parcel.weight_band_price":
				in["bands"] = []any{al.Inputs{"up_to_g": int64(500), "price": values[al.Money]}}
			case "units.convert_exact":
				in["value"], in["from"], in["to"] = int64(2), "s", "ms"
			case "metrics.covariance_int", "metrics.linear_fit_int", "metrics.theil_sen_slope_int":
				in["rows"] = []any{al.Inputs{"frequency": int64(1), "amplitude": int64(2)}, al.Inputs{"frequency": int64(3), "amplitude": int64(5)}}
				in["x"], in["y"] = "frequency", "amplitude"
				if _, ok := in["mode"]; ok {
					in["mode"] = "sample"
				}
			case "metrics.robust_spread_int":
				in["samples"] = []any{int64(1), int64(2), int64(3)}
			case "metrics.weighted_quantile_int":
				in["samples"], in["percentile"] = []any{al.Inputs{"value": int64(1), "weight": int64(2)}}, int64(50)
			case "metrics.fresh_value_band_runs_int":
				in["samples"] = []any{al.Inputs{"time": int64(0), "value": int64(1)}}
				in["start"], in["end"], in["max_age"] = int64(0), int64(1), int64(1)
				in["low"], in["high"] = int64(0), int64(2)
			case "metrics.time_weighted_quantiles_int":
				in["samples"] = []any{al.Inputs{"time": int64(0), "value": int64(1)}}
				in["start"], in["end"], in["max_age"] = int64(0), int64(1), int64(1)
				in["percentiles"] = []any{int64(50)}
			case "metrics.linear_resample_rational_int", "metrics.linear_integral_rational_int":
				in["samples"] = []any{al.Inputs{"at": int64(0), "value": int64(-2)}, al.Inputs{"at": int64(3), "value": int64(1)}}
				in["max_gap"] = int64(3)
				if _, ok := in["times"]; ok {
					in["times"] = []any{int64(1)}
				} else {
					in["start"], in["end"] = int64(0), int64(1)
				}
			case "metrics.step_resample_int", "metrics.step_integral_int":
				in["samples"] = []any{al.Inputs{"time": int64(1), "value": int64(7)}}
				if _, ok := in["times"]; ok {
					in["times"] = []any{int64(2)}
				} else {
					in["start"], in["end"] = int64(1), int64(2)
				}
			case "metrics.bucket_stats_int", "metrics.bucket_last_int":
				in["samples"] = []any{al.Inputs{"time": int64(-1), "value": int64(7)}}
				in["origin"], in["width"], in["through"] = int64(2), int64(5), int64(7)
			case "time.bucket_bounds":
				in["time"], in["origin"], in["width"] = int64(-1), int64(2), int64(5)
			case "time.overlap_profile", "time.interval_coverage", "time.earliest_free_slot":
				in["period"] = al.Inputs{"start": int64(0), "end": int64(10)}
				in["intervals"] = []any{al.Inputs{"start": int64(-5), "end": int64(3)}, al.Inputs{"start": int64(2), "end": int64(7)}}
			case "time.internal_interval_gaps":
				in["shorter_than"] = int64(3)
				in["intervals"] = []any{al.Inputs{"start": int64(0), "end": int64(2)}, al.Inputs{"start": int64(4), "end": int64(6)}}
			case "time.coalesce_labeled_intervals":
				in["rows"] = []any{al.Inputs{"group": "fixture", "id": "first", "start": int64(-2), "end": int64(1)}}
				in["join_touching"] = false
			case "time.interval_union", "time.interval_intersection", "time.interval_subtract":
				for _, field := range []string{"intervals", "left", "right", "base", "remove"} {
					if _, ok := in[field]; ok {
						in[field] = []any{al.Inputs{"start": int64(-7), "end": int64(5)}}
					}
				}
			case "records.pivot_sparse", "records.unpivot_sparse":
				in["keys"], in["column_field"], in["value_field"] = []any{"row"}, "column", "value"
				in["columns"] = []any{al.Inputs{"from": int64(1), "name": "label", "kind": "string", "nullable": false}}
				if spec.Name == "records.pivot_sparse" {
					in["rows"] = []any{al.Inputs{"row": int64(1), "column": int64(1), "value": "sample"}}
				} else {
					in["rows"] = []any{al.Inputs{"row": int64(1), "label": "sample"}}
				}
			case "records.unpivot_fields", "records.pivot_fields":
				in["keys"], in["fields"] = []any{"id"}, []any{"units"}
				if spec.Name == "records.unpivot_fields" {
					in["rows"] = []any{al.Inputs{"id": int64(7), "units": int64(9)}}
				} else {
					in["rows"] = []any{al.Inputs{"key": []any{int64(7)}, "field": "units", "value": int64(9)}}
				}
			case "records.order_by", "records.dense_rank_by":
				in["order"] = []any{al.Inputs{"field": "n", "kind": "int64", "direction": "desc", "nulls": "last"}}
			case "records.partition_by":
				in["keys"] = []any{al.Inputs{"field": "n", "kind": "int64"}}
			case "records.project_mapping":
				in["columns"] = al.Inputs{"record_id": "id"}
			case "records.drop_columns":
				in["columns"], in["missing"] = []any{"id"}, "error"
			case "json.read_scalar_text":
				in["text"], in["pointer"], in["kind"] = `{"value":58.2}`, "/value", "number_or_string"
			case "json.read_string_array":
				in["text"], in["pointer"] = `{"value":["one"]}`, "/value"
			case "records.where_json_string_equals":
				in["rows"], in["raw_field"], in["pointer"], in["equals"] = []any{al.Inputs{"raw": `{"name":"yes"}`}}, "raw", "/name", "yes"
			case "url.filter_https_paths":
				in["host"], in["path_prefix"], in["max_bytes"], in["items"] = "example.test", "/a/", int64(128), []any{"https://example.test/a/b"}
			case "history.seed_int_points", "history.append_int_changes":
				in["history"], in["rows"], in["key"], in["value"], in["point_value"], in["at"], in["capacity"] = al.Inputs{}, []any{al.Inputs{"id": "a", "value": int64(7)}}, "id", "value", "point", int64(10), int64(24)
			case "array.string_records":
				in["field"], in["items"] = "value", []any{"u"}
			case "text.cut_before":
				in["separator"] = ","
			case "text.regex_capture":
				in["text"], in["pattern"], in["group"] = "abc", "(b)", int64(1)
			case "integer.parse_scaled_decimal":
				in["text"], in["point"], in["group"], in["scale"] = "1 234,50", ",", " ", int64(2)
			case "integer.parse_decimal":
				in["text"] = "9223372036854775807"
			case "number.round_scaled":
				in["text"], in["scale"], in["max_abs"] = "58.725705", int64(1000000), int64(90)
			case "records.collect_pointer_objects":
				in["pointer"], in["skip_null"] = "/item", true
			case "records.where_pointer_byte_limit":
				in["pointer"], in["max_bytes"] = "/id", int64(12)
			case "records.expand_array_field":
				in["rows"] = []any{al.Inputs{"id": "a", "items": []any{"x", "y"}}}
				in["field"], in["item_field"], in["index_field"] = "items", "item", "position"
			case "records.coalesce_fields":
				in["rows"], in["fields"] = []any{al.Inputs{"first": true}}, []any{"first", "second"}
				in["output"], in["source"] = "selected", "selected_from"
			case "records.resolve_alias_chains":
				in["aliases"] = []any{al.Inputs{"from": "old", "to": "revised"}, al.Inputs{"from": "revised", "to": "current"}}
			case "records.map_value_aliases":
				in["field"], in["output"], in["missing"] = "code", "mapped", "omit"
				in["rows"], in["aliases"] = []any{al.Inputs{"code": "A"}}, []any{al.Inputs{"from": "A", "to": true}}
			case "time.split_intervals_by_grid_int":
				in["rows"] = []any{al.Inputs{"id": "work", "start": int64(-3), "end": int64(8)}}
				in["origin"], in["width"] = int64(0), int64(5)
			case "records.match_ordered_quantities_int":
				in["supply"] = []any{al.Inputs{"id": "lot", "key": "part", "quantity": int64(3)}}
				in["demand"] = []any{al.Inputs{"id": "request", "key": "part", "quantity": int64(2)}}
			case "time.count_interval_overlaps":
				in["rows"] = []any{al.Inputs{"id": "a", "start": int64(0), "end": int64(2)}, al.Inputs{"id": "b", "start": int64(1), "end": int64(3)}}
				in["witness_limit"] = int64(1)
			case "time.pair_interval_overlaps", "time.pair_all_interval_overlaps":
				in["left"], in["right"] = []any{al.Inputs{"id": "a", "start": int64(0), "end": int64(3)}}, []any{al.Inputs{"id": "b", "start": int64(1), "end": int64(4)}}
			case "records.audit_release_deadlines_int":
				in["expected"] = []any{al.Inputs{"key": "fixture", "observed": int64(0), "opens": int64(1), "due": int64(2)}}
				in["receipts"] = []any{al.Inputs{"key": "fixture", "observed": int64(0), "available": int64(2)}}
				in["cutoff"] = int64(2)
			case "records.observation_revision_history_int":
				in["rows"] = []any{al.Inputs{"key": "fixture", "observed": int64(0), "available": int64(1), "value": int64(2)}}
				in["cutoff"] = int64(1)
			case "records.join_known_asof_keyed":
				in["left_key"], in["right_key"] = "key", "key"
				in["left_decision"], in["right_observed"], in["right_available"] = "decision", "observed", "available"
				in["left"] = []any{al.Inputs{"key": "line", "decision": int64(3)}}
				in["right"] = []any{al.Inputs{"key": "line", "observed": int64(2), "available": int64(3)}}
			case "records.join_asof_keyed":
				in["left_key"], in["right_key"], in["left_tick"], in["right_tick"], in["max_age"] = "id", "id", "tick", "tick", int64(1)
				in["left"], in["right"] = []any{al.Inputs{"id": "sensor", "tick": int64(2)}}, []any{al.Inputs{"id": "sensor", "tick": int64(1)}}
			case "dsv.audit_typed_cells":
				in["delimiter"], in["text"], in["example_limit"] = "comma", "code,active\n0007,TRUE\n", int64(1)
				in["schema"] = al.Inputs{"code": "string", "active": "bool"}
			case "dsv.audit_delimiters":
				in["text"], in["columns"], in["schema"], in["candidates"] = "x;y\na;1", []any{"x", "y"}, al.Inputs{"x": "string", "y": "int64"}, []any{"comma", "semicolon"}
			case "records.group_count_compound":
				in["rows"], in["keys"] = []any{al.Inputs{"a": true}}, []any{"a", "b"}
			case "records.multiset_diff":
				in["before"], in["after"] = []any{al.Inputs{"x": true}}, []any{}
			case "records.project_pointers", "records.pointer_presence":
				in["rows"], in["columns"] = []any{al.Inputs{"nested": al.Inputs{"v": int64(1)}}}, al.Inputs{"flat": "/nested/v"}
				if _, ok := in["missing"]; ok {
					in["missing"] = "omit"
				}
			case "text.line_records_exact":
				in["text"] = "a\r\nb"
			case "records.group_lag":
				in["key"], in["field"], in["output"], in["offset"] = "g", "v", "lag", int64(1)
				in["rows"] = []any{al.Inputs{"g": "a", "v": int64(2)}, al.Inputs{"g": "a", "v": int64(3)}}
			case "records.group_rolling_sum_int":
				in["key"], in["value"], in["output"], in["window"] = "g", "v", "sum", int64(1)
				in["rows"] = []any{al.Inputs{"g": "a", "v": int64(2)}}
			case "records.group_running_sum_int":
				in["key"], in["value"], in["output"] = "g", "v", "sum"
				in["rows"] = []any{al.Inputs{"g": "a", "v": int64(2)}}
			case "records.group_weighted_mean_int":
				in["key"], in["value"], in["weight"] = "g", "v", "w"
				in["rows"] = []any{al.Inputs{"g": "a", "v": int64(2), "w": int64(1)}}
			case "records.forward_fill_grouped":
				in["group"], in["field"] = "g", "v"
				in["rows"] = []any{al.Inputs{"g": "A", "v": false}, al.Inputs{"g": "A"}}
			case "records.fill_missing":
				in["defaults"] = al.Inputs{"source": "fixture"}
			case "records.histogram_int":
				in["rows"], in["field"], in["edges"] = []any{al.Inputs{"amount": int64(3)}}, "amount", []any{int64(0), int64(4)}
			case "records.rank_tag_overlap":
				in["rows"], in["query"], in["limit"] = []any{al.Inputs{"id": "manual", "tags": []any{"sensor"}}}, []any{"sensor"}, int64(1)
			case "records.latest_by":
				in["rows"], in["key"], in["revision"] = []any{al.Inputs{"id": "a", "version": int64(7)}}, "id", "version"
			case "records.group_distinct_count":
				in["rows"], in["group"], in["field"] = []any{al.Inputs{"site": "two", "id": int64(7)}}, "site", "id"
			case "records.group_stats_int", "records.group_percentile_int":
				in["rows"] = []any{al.Inputs{"group": "a", "value": int64(17)}}
				in["key"], in["field"] = "group", "value"
				if _, ok := in["percentile"]; ok {
					in["percentile"] = int64(50)
				}
			case "records.snapshot_apply":
				in["base"] = []any{}
				in["changes"] = []any{al.Inputs{"id": "a", "before": nil, "after": al.Inputs{"id": "a"}}}
			case "http.decode_retry_after":
				in["values"], in["reference_unix"] = []any{"120"}, int64(1)
			case "http.decode_content_range":
				in["values"] = []any{"bytes 0-9/10"}
			case "http.decode_etag":
				in["values"] = []any{`W/"sample,1"`}
			case "http.match_if_none_match":
				in["request_values"], in["current_values"], in["exists"] = []any{`"sample,1", "other"`}, []any{`W/"sample,1"`}, true
			case "http.decode_content_disposition":
				in["values"] = []any{"attachment; filename*=UTF-8''sample%20report.csv"}
			case "http.decode_link_header":
				in["value"] = `</items?page=2>; rel=next`
			case "http.decode_cache_control":
				in["lines"] = []any{"max-age=0"}
			case "sitemap.decode":
				in["text"] = `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>https://archive.example.test/a</loc></url></urlset>`
				in["origin"] = "https://archive.example.test"
			case "url.parse_http":
				in["url"] = "https://docs.example/intro"
			case "url.resolve_http":
				in["base"], in["reference"] = "https://docs.example/intro", "next"
			case "url.query_pairs":
				in["query"] = "a=1&a="
			case "url.encode_query_pairs":
				in["pairs"] = []any{al.Inputs{"key": "a", "value": "1"}}
			case "geo.filter_polygon_e6":
				in["polygon"] = []any{al.Inputs{"lon_e6": int64(0), "lat_e6": int64(0)}, al.Inputs{"lon_e6": int64(3), "lat_e6": int64(0)}, al.Inputs{"lon_e6": int64(0), "lat_e6": int64(3)}}
				in["rows"] = []any{al.Inputs{"lon_e6": int64(1), "lat_e6": int64(1)}}
			case "property.prepare_house_polygon":
				in["source"], in["previous"] = "avito", al.Inputs{}
				in["capture"] = al.Inputs{"captured_at": int64(10), "rows": []any{}}
				in["polygon"] = []any{al.Inputs{"lon_e6": int64(0), "lat_e6": int64(0)}, al.Inputs{"lon_e6": int64(3), "lat_e6": int64(0)}, al.Inputs{"lon_e6": int64(0), "lat_e6": int64(3)}}
			case "property.reconcile_house_capture":
				in["prepared"] = al.Inputs{"availability": "not_obtained", "previous": al.Inputs{"source": "avito", "scope": "regional", "captured_at": nil, "listings": []any{}}}
			case "property.combine_house_registry":
				for _, source := range []string{"avito", "cian"} {
					in[source] = al.Inputs{"state": al.Inputs{"source": source, "scope": "house-test", "listings": []any{}}, "events": []any{}}
					in[source+"_context"] = al.Inputs{"outside": []any{}, "unknown_location": []any{}, "not_house_for_sale": []any{}, "details": []any{}}
				}
			case "property.rows_from_cards":
				in["currency"], in["minor_digits"] = "RUB", int64(2)
				in["cards"] = []any{al.Inputs{"external_id": "a", "title": "Sample", "price_decimal": "25.17", "status": "active"}}
			case "property.scan_from_rows":
				in["source"], in["scope"], in["captured_at"], in["complete"] = "demo", "regional", int64(10), false
				in["rows"] = []any{al.Inputs{"external_id": "a", "title": "Sample", "currency": "RUB", "price_minor": int64(100), "status": "active"}}
			case "property.reconcile_scan":
				in["previous"] = al.Inputs{"source": "demo", "scope": "regional", "captured_at": nil, "listings": []any{}}
				in["scan"] = al.Inputs{"source": "demo", "scope": "regional", "captured_at": int64(10), "complete": true, "listings": []any{al.Inputs{"external_id": "a", "title": "Sample", "price": al.Inputs{"currency": "RUB", "minor": int64(100)}, "status": "active"}}}
			case "html.card_fields":
				in["html"], in["card_selector"] = "<article><h2>Sample</h2></article>", "article"
				in["fields"] = []any{al.Inputs{"name": "title", "selector": "h2", "required": true}}
			case "source.inventory":
				in["policy"], in["manifest"], in["manifest_sha256"], in["evidence"] = `{"schema":1,"allowed_origins":["https://archive.example.invalid"],"allowed_formats":["csv"],"coverage":{"start_unix":100,"end_unix":200},"reference_unix":260,"max_age_seconds":40}`, `{"schema":1,"sources":[{"id":"sensor-ok","origin":"https://archive.example.invalid","format":"csv","revision":"v1","acquired_unix":220,"coverage":{"start_unix":100,"end_unix":200},"sha256":"f904c2d88a3d775f4da64bde840245a2cacee906fd9d324e47ca5fd04d3437de"}]}`, "2741d7e3a3772dccf949ea3ca0c2205b8b92c5d8d3aa9708bb880ef73ed0634a", []any{}
			case "review.mr_reference":
				in["origin"], in["links"] = "https://git.example.invalid", []any{"https://git.example.invalid/team/project/-/merge_requests/17"}
			case "review.mr_policy_decide":
				head := "1111111111111111111111111111111111111111"
				in["rule"] = al.Inputs{"id": "review-a", "revision": int64(1), "enabled": true, "source": "dm", "sender": "peer", "instance": "git-demo", "project": int64(1), "target": "main", "reviewer": "my-reviewer", "expires_ms": int64(2000)}
				in["event"] = al.Inputs{"id": "event-a", "rule_id": "review-a", "rule_revision": int64(1), "authenticated": true, "direct": true, "source": "dm", "sender": "peer", "instance": "git-demo", "project": int64(1), "iid": int64(2), "observed_head": head}
				in["current"] = al.Inputs{"verified": true, "instance": "git-demo", "project": int64(1), "iid": int64(2), "head": head, "target": "main", "state": "open", "draft": false, "ready": true, "observed_ms": int64(1000), "now_ms": int64(1001)}
				in["prior"] = al.Inputs{"instance": "git-demo", "project": int64(1), "iid": int64(2), "head": head, "reviewer": "my-reviewer", "state": "none"}
			case "fixedwidth.inspect", "fixedwidth.decode":
				in["text"], in["width"] = "Å", int64(2)
				in["fields"] = []any{al.Inputs{"name": "site", "start_byte": int64(0), "end_byte": int64(2)}}
			case "text.find_literal_spans":
				in["text"], in["needle"] = "сыр / сыр", "сыр"
			case "text.redact_spans":
				in["text"], in["marker"] = "сыр / сыр", "[x]"
				in["spans"] = []any{al.Inputs{"start_byte": int64(0), "end_byte": int64(6)}}
			case "records.merge_three_way":
				in["key"] = "id"
				in["base"], in["left"], in["right"] = []any{}, []any{}, []any{}
			case "json.merge_three_way":
				in["base"], in["left"], in["right"] = al.Inputs{"a": int64(0)}, al.Inputs{"a": int64(1)}, al.Inputs{"a": int64(0), "b": int64(2)}
			case "json.pointer_get", "json.pointer_replace", "json.pointer_remove":
				in["document"], in["pointer"] = al.Inputs{"id": "a"}, "/id"
				if _, ok := in["replacement"]; ok {
					in["replacement"] = al.Inputs{"value": "b"}
				}
			case "archive.cpio_newc_create_bytes":
				in["entries"] = []any{al.Inputs{"path": "item.bin", "kind": "file", "data": "AP8="}}
			case "archive.cpio_newc_read_text", "archive.cpio_newc_read_bytes", "archive.cpio_newc_list":
				in["data"], in["path"] = "MDcwNzAxMDAwMDAwMDAwMDAwODE4MDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMTAwMDAwMDAwMDAwMDAwMDEwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDA5MDAwMDAwMDBpdGVtLnR4dAAAeAAAADA3MDcwMTAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDEwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwYjAwMDAwMDAwVFJBSUxFUiEhIQAAAAA=", "item.txt"
				if spec.Name == "archive.cpio_newc_list" {
					delete(in, "path")
				}
			case "archive.tar_create_bytes":
				in["entries"] = []any{al.Inputs{"name": "report.bin", "data": "AP8="}}
			case "archive.tar_list", "archive.tar_read_text", "archive.tar_read_bytes":
				var buf bytes.Buffer
				w := tar.NewWriter(&buf)
				if err := w.WriteHeader(&tar.Header{Name: "item.txt", Size: 1, Mode: 0600, Format: tar.FormatUSTAR}); err != nil {
					t.Fatal(err)
				}
				if _, err := w.Write([]byte("x")); err != nil {
					t.Fatal(err)
				}
				if err := w.Close(); err != nil {
					t.Fatal(err)
				}
				in["data"] = base64.StdEncoding.EncodeToString(buf.Bytes())
				if _, ok := in["path"]; ok {
					in["path"] = "item.txt"
				}
			case "archive.zip_metadata_changes":
				in["before"], in["after"] = "UEsDBBQAAAAAAAAAIQDl1F0/AwAAAAMAAAAMAAAAb2Jzb2xldGUudHh0b2xkUEsDBBQAAAAAAAAAIQCLntnTAQAAAAEAAAAJAAAAbm90ZXMudHh0QVBLAwQUAAAAAAAAACEAC0jwywQAAAAEAAAACAAAAHNhbWUudHh0a2VlcFBLAQIUAxQAAAAAAAAAIQDl1F0/AwAAAAMAAAAMAAAAAAAAAAAAAACAAQAAAABvYnNvbGV0ZS50eHRQSwECFAMUAAAAAAAAACEAi57Z0wEAAAABAAAACQAAAAAAAAAAAAAAgAEtAAAAbm90ZXMudHh0UEsBAhQDFAAAAAAAAAAhAAtI8MsEAAAABAAAAAgAAAAAAAAAAAAAAIABVQAAAHNhbWUudHh0UEsFBgAAAAADAAMApwAAAH8AAAAAAA==", "UEsDBBQAAAAIAAAAIQALSPDLBgAAAAQAAAAIAAAAc2FtZS50eHTLTk0tAABQSwMEFAAAAAgAAAAhADHP0EoDAAAAAQAAAAkAAABub3Rlcy50eHRzAgBQSwMEFAAAAAgAAAAhAGdBV5gGAAAABAAAAAkAAABndWlkZS50eHQrSk1MAQBQSwECFAMUAAAACAAAACEAC0jwywYAAAAEAAAACAAAAAAAAAAAAAAAgAEAAAAAc2FtZS50eHRQSwECFAMUAAAACAAAACEAMc/QSgMAAAABAAAACQAAAAAAAAAAAAAAgAEsAAAAbm90ZXMudHh0UEsBAhQDFAAAAAgAAAAhAGdBV5gGAAAABAAAAAkAAAAAAAAAAAAAAIABVgAAAGd1aWRlLnR4dFBLBQYAAAAAAwADAKQAAACDAAAAAAA="
			case "archive.zip_list", "archive.zip_read_text", "archive.zip_read_bytes":
				in["data"] = "UEsDBBQAAAAAAAAAIVAAAAAAAAAAAAAAAAAGAAAAbm90ZXMvUEsDBBQAAAAAAAAAIVC5vrq+FwAAABcAAAAQAAAAbm90ZXMvcmVwb3J0LnR4dNCh0LrQu9Cw0LQ6IHJlYWR5IPCfp6oKUEsDBBQAAAAAAAAAIVDU55r5CgAAAAoAAAAJAAAAZXh0cmEudHh0UmVmZXJlbmNlClBLAQIUAxQAAAAAAAAAIVAAAAAAAAAAAAAAAAAGAAAAAAAAAAAAAADtQQAAAABub3Rlcy9QSwECFAMUAAAAAAAAACFQub66vhcAAAAXAAAAEAAAAAAAAAAAAAAApIEkAAAAbm90ZXMvcmVwb3J0LnR4dFBLAQIUAxQAAAAAAAAAIVDU55r5CgAAAAoAAAAJAAAAAAAAAAAAAACkgWkAAABleHRyYS50eHRQSwUGAAAAAAMAAwCpAAAAmgAAAAAA"
				if _, ok := in["path"]; ok {
					in["path"] = "notes/report.txt"
				}
			case "archive.gzip_encode_bytes":
				in["data"] = "AP8="
			case "archive.gzip_decode_bytes":
				in["data"] = "H4sIAAAAAAAC/2P4DwBy/dtsAgAAAA=="
			case "archive.gzip_decode_text":
				in["data"] = "H4sIAAAAAAAC/3POSE3OTk0BAB+DvmIHAAAA"
			case "money.sum", "money.totals_by_currency":
				in["amounts"] = []any{values[al.Money]}
				if _, ok := in["currency"]; ok {
					in["currency"] = "USD"
				}
			case "money.scale":
				in["rounding"] = "half_even"
			case "money.allocate":
				in["weights"] = []any{int64(1), int64(2)}
			case "metrics.percentile_nearest_rank", "metrics.threshold_count", "metrics.histogram",
				"metrics.deltas", "metrics.rolling_sum", "metrics.rolling_extrema_int", "metrics.max_drop_int", "metrics.violation_runs":
				in["samples"] = []any{int64(1), int64(2)}
				if _, ok := in["bounds"]; ok {
					in["bounds"] = []any{int64(1)}
				}
			case "metrics.window_percentiles", "metrics.pool_windows":
				in["windows"] = []any{al.Inputs{"window": "a", "samples": []any{int64(1)}}}
			case "records.join_full":
				in["left_keys"], in["right_keys"] = []any{"id"}, []any{"id"}
			case "quality.join_coverage", "quality.join_expansion":
				in["left_keys"], in["right_keys"] = []any{"id"}, []any{"id"}
				in["left"], in["right"] = []any{al.Inputs{"id": "a"}}, []any{al.Inputs{"id": "a"}}
			case "quality.audit_presence_rules", "quality.audit_int_relations":
				op := "exactly_one"
				in["rows"] = []any{al.Inputs{"x": int64(0)}}
				if spec.Name == "quality.audit_int_relations" {
					op = "le"
					in["rows"] = []any{al.Inputs{"x": int64(0), "y": int64(1)}}
				}
				in["rules"] = []any{al.Inputs{"op": op, "fields": []any{"x", "y"}}}
				in["witness_limit"] = int64(1)
			case "quality.audit_portable_paths":
				in["entries"], in["witness_limit"] = []any{al.Inputs{"path": "Reports/A.csv", "kind": "file"}}, int64(1)
			case "quality.audit_compound_reference":
				in["children"] = []any{al.Inputs{"site": "a", "id": int64(1)}}
				in["references"] = []any{al.Inputs{"location": "a", "ref": int64(1)}}
				in["keys"] = []any{al.Inputs{"child": "site", "reference": "location", "kind": "string"}, al.Inputs{"child": "id", "reference": "ref", "kind": "int64"}}
				in["witness_limit"] = int64(1)
			case "quality.functional_dependency":
				in["determinants"], in["dependents"], in["witness_limit"] = []any{"id"}, []any{"scale"}, int64(1)
				in["rows"] = []any{al.Inputs{"id": "a", "scale": int64(1)}}
			case "quality.column_types":
				in["schema"] = al.Inputs{"id": "string"}
			case "json.profile_paths":
				in["text"] = `{"items":[{"id":1},{"id":null}]}`
			case "json.decode_array", "json.decode_records", "json.inspect_document":
				in["text"] = `[{"id":1}]`
			case "jsonseq.encode":
				in["values"] = []any{al.Inputs{"id": int64(1)}, false, nil}
			case "jsonseq.decode":
				in["text"] = "\x1e{\n\"id\":1\n}\n"
			case "json.decode", "jsonl.decode":
				in["text"] = `{"id":1}`
			case "vtt.encode":
				in["rows"] = []any{al.Inputs{"start_ms": int64(1000), "end_ms": int64(2000), "text": "demo"}}
			case "vtt.decode":
				in["text"] = "WEBVTT\n\n00:01.000 --> 00:02.000\ntext"
			case "srt.decode", "srt.decode_timing_for_audit":
				in["text"] = "1\n00:00:00,000 --> 00:00:00,010\ntext\n"
			case "srt.encode":
				in["rows"] = []any{al.Inputs{"start_ms": int64(0), "end_ms": int64(10), "text": "text"}}
			case "dsv.export_typed":
				in["delimiter"] = "tab"
				fallthrough
			case "csv.export_typed":
				in["rows"] = []any{al.Inputs{"id": int64(17)}}
				in["schema"] = al.Inputs{"id": "int64"}
			case "csv.export_escape_locations":
				in["columns"] = []any{"id"}
			case "dsv.decode_typed":
				in["delimiter"] = "comma"
				fallthrough
			case "csv.inspect", "csv.require_header", "csv.decode_typed":
				in["text"] = "id,ready\n17,true\n"
				if _, ok := in["columns"]; ok {
					in["columns"] = []any{"id", "ready"}
				}
				if _, ok := in["schema"]; ok {
					in["schema"] = al.Inputs{"id": "int64", "ready": "bool"}
				}
			case "csv.decode":
				in["text"] = "id\na\n"
			case "openapi.operations", "openapi.select_operation":
				in["text"] = "{\"openapi\":\"3.1.0\",\"paths\":{\"/api/status\":{\"get\":{\"operationId\":\"status\"}}}}"
				if _, ok := in["method"]; ok {
					in["method"], in["path"] = "GET", "/api/status"
				}
			case "html.render_static_table":
				in["caption"] = "Count"
				in["columns"] = []any{al.Inputs{"key": "n", "label": "Number", "kind": "int64"}}
			case "html.select_attributes":
				in["html"], in["selector"], in["attributes"] = `<a href="/saved">omit this text</a>`, "a", []any{"href", "title"}
			case "html.select_elements":
				in["html"] = "<section><p>checked</p></section>"
				in["selector"] = "section > p"
			case "html.document_metadata", "html.outline":
				in["html"] = "<title>Checked</title><h1>Checked</h1>"
			case "html.table_grid", "html.table_grid_spans":
				in["html"] = "<table><tr><th>Checked</th></tr><tr><td>Yes</td></tr></table>"
				in["index"] = int64(0)
			case "html.feed":
				in["html"] = `<section id="feed" data-view="current" data-complete="yes" data-count="0" data-page="1" data-pages="1"></section>`
			case "rss.decode":
				in["text"] = `<rss version="2.0"><channel><title>Demo</title><link>https://example.org/</link><description>Demo</description><item><guid>id</guid><title>Demo</title></item></channel></rss>`
			case "atomfeed.decode":
				in["text"] = `<feed xmlns="http://www.w3.org/2005/Atom"><title>Demo</title><id>urn:example:feed</id><updated>2024-01-01T00:00:00Z</updated><entry><title>Demo</title><id>urn:example:1</id><updated>2024-01-01T00:00:00Z</updated></entry></feed>`
			case "jsonfeed.decode":
				in["text"] = `{"version":"https://jsonfeed.org/version/1.1","title":"Demo","items":[{"id":"a","content_text":"Demo"}]}`
			case "opml.subscriptions":
				in["text"] = `<opml version="2.0"><head><title>Demo</title></head><body><outline text="Demo" xmlUrl="https://example.org/feed.xml"/></body></opml>`
			case "gpx.decode_trackpoints_e6":
				in["text"] = `<gpx xmlns="http://www.topografix.com/GPX/1/1" version="1.1" creator="Demo"><trk><trkseg><trkpt lat="1.000001" lon="-2"/></trkseg></trk></gpx>`
			case "worksheet.resolve_member":
				in["workbook"] = `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Named" sheetId="1" r:id="rId7"/></sheets></workbook>`
				in["relationships"] = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId7" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/a.xml"/></Relationships>`
				in["sheet"] = "Named"
			case "worksheet.decode_shared_strings":
				in["text"] = `<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><si><t>test</t></si></sst>`
			case "worksheet.decode_ods_cells":
				in["text"] = `<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" office:version="1.3"><office:body><office:spreadsheet><table:table table:name="Fixture"><table:table-row><table:table-cell office:value-type="float" office:value="0"/></table:table-row></table:table></office:spreadsheet></office:body></office:document-content>`
				in["sheet"], in["row_limit"], in["column_limit"] = "Fixture", int64(1), int64(1)
			case "worksheet.decode_exported_cells":
				in["text"] = `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" s="0" t="s"><v>0</v></c></row></sheetData></worksheet>`
				in["shared_strings"] = []any{"test"}
			case "worksheet.decode_sparse":
				in["text"] = `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1"><v>1</v></c></row></sheetData></worksheet>`
			case "xml.attribute_rows":
				in["text"] = `<demo key="demo"/>`
				in["path"] = []any{al.Inputs{"namespace": "", "local": "demo"}}
				in["columns"] = []any{al.Inputs{"field": "id", "namespace": "", "local": "key"}}
			case "xml.select_attribute":
				in["text"] = `<demo key="demo"/>`
				in["path"] = []any{al.Inputs{"namespace": "", "local": "demo"}}
				in["attribute"] = al.Inputs{"namespace": "", "local": "key"}
			case "xml.profile_element_paths":
				in["text"] = `<demo xmlns="urn:demo"><row/><row>text</row></demo>`
			case "xml.root_name", "xml.select_text":
				in["text"] = `<demo>yes</demo>`
				if _, ok := in["path"]; ok {
					in["path"] = []any{al.Inputs{"namespace": "", "local": "demo"}}
				}
			case "feed.merge_identity", "feed.changed_content":
				row := []any{al.Inputs{"source": "demo", "id": "a", "title": "", "url": "", "published": "", "text": "Demo"}}
				for k := range in {
					in[k] = row
				}
			case "records.unique_by":
				in["policy"] = "error"
			case "array.flatten":
				in["items"] = []any{[]any{"id"}}
			case "object.merge_disjoint":
				in["right"] = al.Inputs{"other": "value"}
			case "records.rename_field":
				in["to"] = "renamed"
			case "records.where_int_range", "records.min_int", "records.max_int", "records.mean_int", "records.median_int", "records.top_int":
				in["field"] = "n"
			case "records.sum":
				in["key"] = "n"
			case "encoding.base64_decode":
				in["text"] = "aGVsbG8="
			case "time.decode_elapsed_duration":
				in["text"] = "P1DT2H3M4.000000001S"
			case "time.decode_rfc3339_instant":
				in["text"] = "1969-12-31T23:59:59.999999999Z"
			case "time.normalize", "time.rfc3339_to_unix":
				in["time"] = "2020-01-01T00:00:00Z"
			case "time.delta":
				in["start"] = "2020-01-01T00:00:00Z"
				in["end"] = "2020-01-01T00:00:01Z"
			}
			got, err := c.Invoke(context.Background(), spec.Key(), in, al.Limits{})
			if err != nil || !al.Matches(spec.Output, got) {
				t.Fatalf("%v: %v", spec.Name, err)
			}
			if strings.HasPrefix(spec.Name, "logic.equal_") && got != true {
				t.Fatal("equality")
			}
			if strings.HasPrefix(spec.Name, "object.set_") && in["object"].(al.Inputs)["id"] != "a" {
				t.Fatal("mutated input")
			}
			if _, err = c.Invoke(context.Background(), spec.Key(), al.Inputs{}, al.Limits{}); !al.Is(err, al.Invalid) {
				t.Fatal("invalid input accepted")
			}
		})
	}
}

func TestArithmeticBounds(t *testing.T) {
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	for _, op := range []struct {
		fn   string
		a, b int64
	}{
		{"add", math.MaxInt64, 1}, {"add", math.MinInt64, -1}, {"multiply", math.MinInt64, -1}, {"multiply", -1, math.MinInt64}, {"multiply", math.MaxInt64, 2},
	} {
		_, err := c.Invoke(context.Background(), "integer."+op.fn+"@1.0.0", al.Inputs{"left": op.a, "right": op.b}, al.Limits{})
		if !al.Is(err, al.Invalid) {
			t.Fatal(op)
		}
	}
}
