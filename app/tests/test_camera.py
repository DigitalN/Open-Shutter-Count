"""Running the tool, and what the result screen makes of what it says."""

import json
import subprocess
from datetime import datetime
from types import SimpleNamespace

import pytest

import camera
from camera import Camera, ToolError, count_text, parse_read, summarize
from conftest import BODY_SERIAL


def fake_run(stdout="", stderr="", returncode=0, calls=None, raises=None):
    def run(arguments, **kwargs):
        if calls is not None:
            calls.append(arguments)
        if raises:
            raise raises
        return SimpleNamespace(stdout=stdout, stderr=stderr, returncode=returncode)
    return run


def test_list_runs_the_tool_and_sends_nothing_else(fixture):
    calls = []
    devices = Camera("/x/openshuttercount", run=fake_run(json.dumps(fixture("list-r8.json")), calls=calls)).list()
    assert calls == [["/x/openshuttercount", "list", "--json"]]
    assert devices[0]["name"] == "Canon EOS R8"
    assert "serial" not in devices[0]


def test_an_empty_list_is_no_camera():
    assert Camera("t", run=fake_run("null\n")).list() == []
    assert Camera("t", run=fake_run("[]\n")).list() == []


def test_a_tool_that_fails_to_list_says_so():
    with pytest.raises(ToolError, match="libusb"):
        Camera("t", run=fake_run("libusb-1.0 could not be loaded", returncode=1)).list()
    with pytest.raises(ToolError, match="didn't run"):
        Camera("t", run=fake_run(raises=FileNotFoundError("no such file"))).list()


def test_read_passes_a_trace_and_gives_it_back(fixture):
    calls = []

    def run(arguments, **kwargs):
        calls.append(arguments)
        trace = arguments[arguments.index("--trace") + 1]
        with open(trace, "w", encoding="utf-8") as f:
            f.write(fixture("trace-r8.json"))
        return SimpleNamespace(stdout=json.dumps(fixture("read-r8.json")), stderr="", returncode=0)

    output, messages, trace = Camera("t", run=run, note="Open Shutter Count 0.5.0").read()
    assert calls[0][:4] == ["t", "read", "--json", "--raw"]
    assert "--serial" in calls[0]  # for the result screen
    assert calls[0][-2:] == ["--note", "Open Shutter Count 0.5.0"]
    assert output["reading"]["model"] == "EOS R8"
    assert '"entries"' in trace


def test_a_read_that_hangs_is_a_camera_that_stopped_answering():
    output, _, _ = Camera("t", run=fake_run(raises=subprocess.TimeoutExpired("t", 120))).read()
    assert output["error"]["kind"] == camera.NO_ANSWER


def test_what_the_tool_printed_when_it_failed(fixture):
    busy = parse_read(json.dumps(fixture("read-busy.json")), "", 1)
    assert busy["error"]["kind"] == camera.BUSY
    assert parse_read("panic: oops", "", 2)["error"] == {"kind": camera.FAILED, "message": "panic: oops"}
    assert parse_read("", "", 1)["error"]["message"] == "exit status 1"


def test_counts():
    assert count_text({"value": 2000, "min": 1001, "range": True}) == "1,001 to 2,000"
    assert count_text({"value": 999, "range": True}) == "0 to 999"
    assert count_text({"value": 26374}) == "26,374"
    assert count_text({"value": 0, "range": True}) == "0"
    assert count_text({"value": 1, "error": "MPU timeout"}) == "couldn't be read"


def test_an_r8_reads_as_tested(fixture):
    s = summarize(fixture("read-r8.json"))
    assert s["ok"] and s["tested"]
    assert s["headline"] == "Success! We've read your shutter count."
    assert s["detail"] == ""  # nothing under the headline for a tested body
    # Just the names and counts: not where each was read from, or why they're ranges.
    assert s["counters"] == [
        {"label": "Mechanical shutter", "text": "1,001 to 2,000"},
        {"label": "Electronic shutter", "text": "19,001 to 20,999"},
        {"label": "All photos", "text": "21,001 to 22,000"}]
    assert "note" not in s


def test_a_reading_shows_the_camera_its_serial_number_and_the_date(fixture):
    s = summarize(fixture("read-r8.json"), read_at=datetime(2026, 11, 5, 9, 30))
    assert (s["model"], s["serial"], s["read_on"]) == ("Canon R8", BODY_SERIAL, "November 5, 2026")


def test_a_camera_that_didnt_report_its_serial_number_shows_none(fixture):
    output = fixture("read-r8.json")
    del output["reading"]["serial_number"]
    assert summarize(output)["serial"] == ""
    assert summarize(fixture("read-80d.json"))["serial"] == ""  # read by the factory channel


def test_a_failed_read_shows_no_serial_number(fixture):
    assert summarize(fixture("read-powershot.json"))["serial"] == ""


def test_another_rf_body_says_its_not_fully_tested(fixture):
    s = summarize(fixture("read-r6.json"))
    assert s["ok"] and not s["tested"]
    assert s["headline"] == "Success! We've read your shutter count."
    assert s["detail"] == "Not fully tested on the Canon R6; if these numbers look wrong, please open an issue."


def test_an_ef_body_and_a_90d_read_as_not_fully_tested(fixture):
    ef = summarize(fixture("read-80d.json"))
    assert ef["ok"] and not ef["tested"]
    assert ef["detail"].startswith("Not fully tested on the Canon 80D")
    assert [c["label"] for c in ef["counters"]] == ["Shutter actuations", "Mirror actuations", "Total counter"]
    assert ef["counters"][0]["text"] == "26,354"

    d90 = summarize(fixture("read-90d.json"))
    assert d90["ok"] and not d90["tested"]
    assert [(c["label"], c["text"]) for c in d90["counters"]] == [
        ("Mechanical shutter", "6,001 to 7,000"),
        ("Electronic shutter", "1 to 1,999"),
        ("All photos", "7,001 to 8,000"),
    ]


def test_a_camera_that_cant_be_read_yet(fixture):
    s = summarize(fixture("read-powershot.json"))
    assert not s["ok"]
    assert s["headline"] == "Can't read the Canon PowerShot G7 X Mark III yet"
    assert s["detail"] == "Please open an issue, so it can be worked out."


def test_another_app_holding_the_camera_shows_the_tools_hint(fixture):
    s = summarize(fixture("read-busy.json"))
    assert s["headline"] == "Another app is using the camera"
    assert s["hint"].startswith("EOS Utility has the camera open.")
    assert "\n" not in s["hint"], "the terminal's line breaks are taken out"


def test_the_wrong_usb_mode_names_the_setting(fixture):
    s = summarize(fixture("read-wrong-usb-mode.json"))
    assert s["kind"] == camera.WRONG_USB_MODE
    assert "Choose USB connection app > Photo Import/Remote Control" in s["detail"]
    assert "page 4" in s["detail"]


def test_no_camera_and_no_answer(fixture):
    s = summarize(fixture("read-no-camera.json"))
    assert s["headline"] == "No camera found"
    assert "another make" in s["detail"]
    assert s["hint"].startswith("- Switch the camera on")
    assert "docs/" not in s["hint"]
    assert summarize(fixture("read-no-answer.json"))["headline"] == "The camera stopped answering"


def test_a_failed_usb_connection_says_what_to_try(fixture):
    s = summarize(fixture("read-usb-error.json"))
    assert not s["ok"]
    assert s["kind"] == camera.USB_ERROR
    assert s["headline"] == "The USB connection to the camera failed"
    assert s["detail"] == (
        "Plug the camera straight into the Mac, not through a hub or dock. Try another cable, a USB 2 one if "
        "you have it: these cameras are more reliable on USB 2, and on the 5D Mark IV a USB 2 Micro-B plug fits "
        "its port. Make sure built-in Wi-Fi is off. Switch the camera off and on, then click Read Again. If it "
        "still fails, please open an issue.")
    assert s["hint"] == "", "the tool's hint says the same, so it isn't said twice"
    assert "LIBUSB_ERROR_IO (-1); libusb said: transfer error: device not responding" in s["message"]


def test_unwrap():
    assert camera.unwrap("Quit it completely: it may\nstill be running.\n\nThen try again.") == (
        "Quit it completely: it may still be running.\n\nThen try again.")
    assert camera.unwrap("Check that:\n  - one\n    more\n  - two") == "Check that:\n- one more\n- two"


def test_the_camera_is_named_from_the_device_list_before_its_read(fixture):
    assert camera.camera_name({}, fixture("list-r8.json")) == "Canon R8"
    assert camera.camera_name({}, [{"name": "Canon camera"}]) == ""


def test_cameras_go_by_the_names_people_call_them():
    assert camera.plain_name("Canon EOS R8") == "Canon R8"
    assert camera.plain_name("EOS R8") == "Canon R8"
    assert camera.plain_name("Canon EOS 5D Mark IV") == "Canon 5D Mark IV"
    assert camera.plain_name("Canon PowerShot G7 X Mark III") == "Canon PowerShot G7 X Mark III"
    assert camera.plain_name("") == ""
