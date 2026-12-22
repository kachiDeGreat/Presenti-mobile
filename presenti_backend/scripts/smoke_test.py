#!/usr/bin/env python3
"""End-to-end smoke test for the Presenti API.

Requires the API, worker, Postgres, Redis and Mailpit to be running.
Every user is created with a unique email so the script is re-runnable.
"""

import json
import os
import re
import sys
import time
import urllib.error
import urllib.request
import uuid

API = "http://localhost:8000/api/v1"
MAILPIT = "http://localhost:8025/api/v1"

# Real face videos for the ONNX engine. When unset the script falls back to a
# dummy file, which only the development engine accepts.
# A challenge asks for two ordered actions (look_left/right/up/down); to run
# against the real ONNX engine supply a clip per ordered pair, e.g.
#   SMOKE_FACE_VIDEO_LOOK_LEFT_LOOK_RIGHT=/path/to/left_right.mp4
FACE_ENROLL_VIDEO = os.environ.get("SMOKE_FACE_ENROLL_VIDEO", "")

failures = []


def request(method, url, body=None, token=None):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", f"Bearer {token}")

    try:
        with urllib.request.urlopen(req) as resp:
            raw = resp.read().decode()
            return resp.status, (json.loads(raw) if raw else None)
    except urllib.error.HTTPError as err:
        raw = err.read().decode()
        try:
            return err.code, json.loads(raw)
        except json.JSONDecodeError:
            return err.code, raw


def multipart_request(method, url, fields, file_field, filename, content, token=None):
    boundary = "----presenti" + uuid.uuid4().hex
    chunks = []
    for key, value in (fields or {}).items():
        chunks.append(f"--{boundary}\r\n".encode())
        chunks.append(f'Content-Disposition: form-data; name="{key}"\r\n\r\n'.encode())
        chunks.append(str(value).encode())
        chunks.append(b"\r\n")
    chunks.append(f"--{boundary}\r\n".encode())
    chunks.append(
        f'Content-Disposition: form-data; name="{file_field}"; filename="{filename}"\r\n'.encode()
    )
    chunks.append(b"Content-Type: video/mp4\r\n\r\n")
    chunks.append(content)
    chunks.append(b"\r\n")
    chunks.append(f"--{boundary}--\r\n".encode())
    body = b"".join(chunks)

    req = urllib.request.Request(url, data=body, method=method)
    req.add_header("Content-Type", f"multipart/form-data; boundary={boundary}")
    if token:
        req.add_header("Authorization", f"Bearer {token}")

    try:
        with urllib.request.urlopen(req) as resp:
            raw = resp.read().decode()
            return resp.status, (json.loads(raw) if raw else None)
    except urllib.error.HTTPError as err:
        raw = err.read().decode()
        try:
            return err.code, json.loads(raw)
        except json.JSONDecodeError:
            return err.code, raw


def read_video(path, fallback):
    if path and os.path.exists(path):
        with open(path, "rb") as handle:
            return handle.read()
    return fallback


CHALLENGE_ACTIONS = ("look_left", "look_right", "look_up", "look_down")


def video_for_challenge(challenge, fallback):
    actions = challenge.get("actions", []) if isinstance(challenge, dict) else []
    if len(actions) == 2:
        key = "SMOKE_FACE_VIDEO_" + actions[0].upper() + "_" + actions[1].upper()
        path = os.environ.get(key, "")
        if path and os.path.exists(path):
            return read_video(path, fallback)

    # Single-action clips are still useful when a challenge asks for one.
    if len(actions) == 1:
        path = os.environ.get("SMOKE_FACE_VIDEO_" + actions[0].upper(), "")
        if path and os.path.exists(path):
            return read_video(path, fallback)

    return fallback


def wait_for_job(job_id, token, timeout=20.0):
    """Poll GET /face/jobs/{id} until it leaves the pending state."""
    deadline = time.time() + timeout
    last_status = 0
    last_body = None
    while time.time() < deadline:
        last_status, last_body = request("GET", f"{API}/face/jobs/{job_id}", token=token)
        if last_status == 200 and isinstance(last_body, dict) and last_body.get("status") != "pending":
            return last_status, last_body
        time.sleep(0.15)
    return last_status, last_body or {"status": "timeout"}


def check(label, condition, detail=""):
    if condition:
        print(f"  PASS  {label}")
        return True

    print(f"  FAIL  {label} {detail}")
    failures.append(label)
    return False


def latest_otp(email):
    with urllib.request.urlopen(f"{MAILPIT}/messages") as resp:
        messages = json.load(resp)["messages"]

    for message in messages:
        if email not in json.dumps(message):
            continue

        msg_id = message["ID"]
        with urllib.request.urlopen(f"{MAILPIT}/message/{msg_id}") as detail:
            payload = json.load(detail)

        text = json.dumps(payload)
        match = re.search(r"\b(\d{6})\b", text)
        if match:
            return match.group(1)

    return None


def register(role, email, password="correct-horse-battery"):
    return request(
        "POST",
        f"{API}/register",
        {
            "role": role,
            "first_name": "Smoke",
            "last_name": "Test",
            "email": email,
            "password": password,
        },
    )


def verify(email):
    otp = latest_otp(email)
    if not otp:
        return None, "no otp email captured"

    return request("POST", f"{API}/verify-otp", {"email": email, "code": otp})


def login(email, remember_me=False):
    return request(
        "POST",
        f"{API}/login",
        {
            "email": email,
            "password": "correct-horse-battery",
            "remember_me": remember_me,
        },
    )


def main():
    import time

    suffix = str(int(time.time()))

    admin_email = f"admin.{suffix}@presenti.test"
    worker_email = f"worker.{suffix}@presenti.test"

    print("\n== registration ==")
    status, body = register("field_admin", admin_email)
    check("admin register returns 201", status == 201, f"got {status} {body}")

    status, body = register("workforce_member", worker_email)
    check("worker register returns 201", status == 201, f"got {status} {body}")

    status, body = register("field_admin", admin_email)
    check("duplicate email returns 409", status == 409, f"got {status} {body}")

    status, body = register("not_a_role", f"bad.{suffix}@presenti.test")
    check("invalid role returns 400", status == 400, f"got {status} {body}")

    print("\n== email verification ==")
    time.sleep(2)
    status, body = verify(admin_email)
    check("admin OTP verify returns 200", status == 200, f"got {status} {body}")

    status, body = verify(worker_email)
    check("worker OTP verify returns 200", status == 200, f"got {status} {body}")

    print("\n== login ==")
    status, body = login(admin_email)
    check("admin login returns 200", status == 200, f"got {status} {body}")
    admin_token = body["access_token"] if status == 200 else ""
    admin_refresh = body["refresh_token"] if status == 200 else ""
    check(
        "login returns Bearer token metadata",
        body.get("token_type") == "Bearer"
        and body.get("expires_in") == 900
        and body.get("refresh_expires_in") == 86400,
        f"got {body.get('token_type')!r}, {body.get('expires_in')!r}, "
        f"refresh={body.get('refresh_expires_in')!r}",
    )

    status, remembered = login(admin_email, remember_me=True)
    check(
        "remember_me extends the refresh token to 30 days",
        status == 200 and remembered.get("refresh_expires_in") == 2592000,
        f"got {status} refresh_expires_in={remembered.get('refresh_expires_in')!r}",
    )

    status, body = login(worker_email)
    check("worker login returns 200", status == 200, f"got {status} {body}")
    worker_token = body["access_token"] if status == 200 else ""

    status, body = request("GET", f"{API}/users/me", token=admin_token)
    check("GET /users/me returns role", status == 200 and body["user"]["role"] == "field_admin",
          f"got {status} {body}")

    print("\n== organization ==")
    org_payload = {
        "name": "Smoke Chapel",
        "branch": "Lekki",
        "code": f"SM{suffix[-6:]}",
        "country": "NG",
        "region": "Lagos",
        "city": "Lekki",
        "phone": "+2348012345678",
        "timezone": "Africa/Lagos",
        "verification_mode": "GEOFENCE_ONLY",
        "geo": {"latitude": 6.4478, "longitude": 3.4723, "radius_meters": 80},
        "departments": ["Ushering", "Choir"],
        "schedule": {
            "enable_multi_shift": False,
            "mode": "UNIFIED",
            "service_days": [0, 1, 2, 3, 4, 5, 6],
            "allow_late_check_in": True,
            "window_open": "00:00",
            "on_time_cutoff": "23:59",
            "mandatory_sign_out": False,
        },
    }

    status, org = request("POST", f"{API}/organizations", org_payload, token=admin_token)
    check("create organization returns 201", status == 201, f"got {status} {org}")
    org_id = org.get("id") if isinstance(org, dict) else None
    org_code = org_payload["code"]

    if org_code:
        status, body = request("GET", f"{API}/organization-codes/{org_code}")
        check("join-code lookup is public", status == 200, f"got {status} {body}")

    status, body = request("POST", f"{API}/organizations", org_payload, token=worker_token)
    check("worker cannot create an organization", status == 403, f"got {status} {body}")

    status, body = request(
        "POST",
        f"{API}/organizations",
        {**org_payload, "code": f"X{suffix[-5:]}", "country": "NGA"},
        token=admin_token,
    )
    check("invalid country is rejected", status == 400, f"got {status} {body}")

    status, body = request(
        "POST",
        f"{API}/organizations",
        {
            **org_payload,
            "code": f"P{suffix[-5:]}",
            "schedule": {
                "enable_multi_shift": False,
                "mode": "PER_DAY",
                "service_days": [0, 5],
                "per_day": {
                    "0": {"window_open": "08:00", "on_time_cutoff": "08:30"}
                },
            },
        },
        token=admin_token,
    )
    check("PER_DAY missing a service day is rejected", status == 400, f"got {status} {body}")

    status, body = request(
        "POST",
        f"{API}/organizations",
        {
            **org_payload,
            "code": f"B{suffix[-5:]}",
            "schedule": {
                "enable_multi_shift": False,
                "mode": "UNIFIED",
                "service_days": [0],
                "window_open": "00:00",
                "on_time_cutoff": "23:59",
                "shifts": [
                    {"id": "A", "name": "A", "enabled": True, "open": "06:00", "cutoff": "06:30"}
                ],
            },
        },
        token=admin_token,
    )
    check("shift fields are rejected in fixed mode", status == 400, f"got {status} {body}")

    print("\n== membership ==")
    status, body = request(
        "POST",
        f"{API}/memberships/join",
        {"org_code": org_code, "department": "NotADepartment"},
        token=worker_token,
    )
    check("unknown department returns 404", status == 404, f"got {status} {body}")

    status, member = request(
        "POST",
        f"{API}/memberships/join",
        {"org_code": org_code, "department": "Ushering"},
        token=worker_token,
    )
    check("worker join returns 201", status == 201, f"got {status} {member}")
    membership_id = member.get("id") if isinstance(member, dict) else None

    status, body = request(
        "POST",
        f"{API}/memberships/join",
        {"org_code": org_code, "department": "Ushering"},
        token=worker_token,
    )
    check("duplicate join returns 409", status == 409, f"got {status} {body}")

    status, body = request("GET", f"{API}/organizations/me", token=admin_token)
    check(
        "GET /organizations/me returns my organization",
        status == 200 and body.get("id") == org_id and body.get("churchCode") == org_code,
        f"got {status} {body}",
    )

    status, body = request("GET", f"{API}/users/me", token=admin_token)
    check(
        "/users/me exposes the caller's organization",
        status == 200 and (body.get("organization") or {}).get("id") == org_id,
        f"got {status} {body}",
    )

    status, body = request(
        "POST",
        f"{API}/organizations",
        {**org_payload, "code": f"Y{suffix[-5:]}"},
        token=admin_token,
    )
    check("a second organization is rejected", status == 409, f"got {status} {body}")

    status, body = request("GET", f"{API}/organizations/{org_id}/members", token=admin_token)
    check("admin lists members", status == 200 and body["total"] >= 1, f"got {status} {body}")

    unaffiliated_email = f"loner.{suffix}@presenti.test"
    status, body = register("workforce_member", unaffiliated_email)
    check("unaffiliated worker registers", status == 201, f"got {status} {body}")
    time.sleep(2)
    status, body = verify(unaffiliated_email)
    check("unaffiliated worker verifies", status == 200, f"got {status} {body}")
    status, body = login(unaffiliated_email)
    loner_token = body.get("access_token") if status == 200 else ""

    status, body = request("GET", f"{API}/organizations/me", token=loner_token)
    check("organizations/me is 404 before joining", status == 404, f"got {status} {body}")

    status, body = request("GET", f"{API}/organizations/{org_id}/members", token=worker_token)
    check("worker cannot list members", status == 403, f"got {status} {body}")

    print("\n== face verification ==")
    dummy_video = b"\x00\x00\x00\x18ftypmp42" + b"smoke-face-evidence" * 64
    enroll_video = read_video(FACE_ENROLL_VIDEO, dummy_video)

    status, body = multipart_request(
        "POST", f"{API}/face/enroll", {}, "video", "evidence.mp4", enroll_video, token=worker_token
    )
    check("enroll without a challenge is rejected", status == 400, f"got {status} {body}")

    status, enroll_challenge = request(
        "POST", f"{API}/face/challenge", {"purpose": "enroll"}, token=worker_token
    )
    enroll_actions = enroll_challenge.get("actions", []) if isinstance(enroll_challenge, dict) else []
    check(
        "enroll challenge returns four distinct actions",
        status == 201
        and len(enroll_actions) == 4
        and set(enroll_actions) == set(CHALLENGE_ACTIONS),
        f"got {status} {enroll_challenge}",
    )
    enroll_challenge_id = (
        enroll_challenge.get("challenge_id", "") if isinstance(enroll_challenge, dict) else ""
    )

    status, body = multipart_request(
        "POST",
        f"{API}/face/enroll",
        {"challenge_id": enroll_challenge_id},
        "video",
        "evidence.mp4",
        enroll_video,
        token=worker_token,
    )
    check(
        "face enroll accepts the job (202 pending)",
        status == 202 and body.get("status") == "pending" and bool(body.get("job_id")),
        f"got {status} {body}",
    )
    enroll_job_id = body.get("job_id", "") if isinstance(body, dict) else ""

    status, body = multipart_request(
        "POST",
        f"{API}/face/enroll",
        {"challenge_id": enroll_challenge_id},
        "video",
        "evidence.mp4",
        enroll_video,
        token=worker_token,
    )
    check("a used enroll challenge is rejected", status == 409, f"got {status} {body}")

    status, enroll_result = wait_for_job(enroll_job_id, worker_token)
    check(
        "enroll job completes verified",
        status == 200
        and enroll_result.get("status") == "verified"
        and enroll_result.get("enrolled") is True,
        f"got {status} {enroll_result}",
    )

    status, body = request("GET", f"{API}/face/status", token=worker_token)
    check("face status reports enrolled", status == 200 and body.get("enrolled") is True,
          f"got {status} {body}")

    status, challenge = request("POST", f"{API}/face/challenge", {}, token=worker_token)
    challenge_actions = challenge.get("actions", []) if isinstance(challenge, dict) else []
    check(
        "face challenge returns two ordered directed actions",
        status == 201
        and bool(challenge.get("challenge_id"))
        and isinstance(challenge_actions, list)
        and len(challenge_actions) == 2
        and len(set(challenge_actions)) == 2
        and "look_straight" not in challenge_actions
        and all(action in CHALLENGE_ACTIONS for action in challenge_actions),
        f"got {status} {challenge}",
    )
    challenge_id = challenge.get("challenge_id", "") if isinstance(challenge, dict) else ""
    verify_video = video_for_challenge(challenge, dummy_video)

    status, verification = multipart_request(
        "POST",
        f"{API}/face/verify",
        {"challenge_id": challenge_id},
        "video",
        "evidence.mp4",
        verify_video,
        token=worker_token,
    )
    check(
        "face verify accepts the job (202 pending)",
        status == 202 and verification.get("status") == "pending" and bool(verification.get("job_id")),
        f"got {status} {verification}",
    )
    verify_job_id = verification.get("job_id", "") if isinstance(verification, dict) else ""

    status, verify_result = wait_for_job(verify_job_id, worker_token)
    check(
        "verify job completes with a verification proof",
        status == 200
        and verify_result.get("status") == "verified"
        and verify_result.get("verified") is True
        and bool(verify_result.get("verification_id")),
        f"got {status} {verify_result}",
    )
    face_verification_id = (
        verify_result.get("verification_id", "") if isinstance(verify_result, dict) else ""
    )

    status, body = multipart_request(
        "POST",
        f"{API}/face/verify",
        {"challenge_id": challenge_id},
        "video",
        "evidence.mp4",
        verify_video,
        token=worker_token,
    )
    check("a used challenge is rejected", status == 409, f"got {status} {body}")

    print("\n== presence + attendance ==")
    punch = {
        "organization_id": org_id,
        "client_punch_id": f"punch-{suffix}",
        "latitude": 6.4478,
        "longitude": 3.4723,
        "device_id": f"device-{suffix}",
    }

    status, body = request(
        "POST",
        f"{API}/attendance/clock-in",
        {**punch, "client_punch_id": f"punch-no-face-{suffix}", "face_verified": True},
        token=worker_token,
    )
    check("clock-in without face proof is rejected", status == 422, f"got {status} {body}")

    punch["face_verification_id"] = face_verification_id

    status, record = request("POST", f"{API}/attendance/clock-in", punch, token=worker_token)
    check("clock-in inside geofence returns 201", status == 201, f"got {status} {record}")
    check("clock-in records server face verification",
          isinstance(record, dict) and record.get("faceVerified") is True
          and record.get("faceVerificationId") == face_verification_id,
          f"got {record}")

    status, replay = request("POST", f"{API}/attendance/clock-in", punch, token=worker_token)
    check("replayed punch is idempotent (201 same id)",
          status == 201 and replay.get("id") == record.get("id"),
          f"got {status} {replay}")

    status, body = request(
        "POST",
        f"{API}/attendance/clock-in",
        {
            "organization_id": org_id,
            "client_punch_id": f"punch-far-{suffix}",
            "latitude": 6.5,
            "longitude": 3.6,
            "device_id": f"device-{suffix}",
        },
        token=worker_token,
    )
    check("clock-in outside geofence returns 422", status == 422, f"got {status} {body}")

    status, body = request(
        "POST",
        f"{API}/attendance/clock-in",
        {
            "organization_id": org_id,
            "client_punch_id": f"punch-new-{suffix}",
            "latitude": 6.4478,
            "longitude": 3.4723,
            "device_id": f"device-new-{suffix}",
        },
        token=worker_token,
    )
    check("a different device is rejected (1-worker-1-phone)", status == 422, f"got {status} {body}")

    status, body = request("GET", f"{API}/attendance/today?organization_id={org_id}", token=worker_token)
    check("GET /attendance/today returns the punch", status == 200 and body["id"] == record.get("id"),
          f"got {status} {body}")

    status, body = request(
        "POST",
        f"{API}/attendance/clock-out",
        {
            "organization_id": org_id,
            "latitude": 6.4478,
            "longitude": 3.4723,
            "device_id": f"device-{suffix}",
        },
        token=worker_token,
    )
    check("clock-out returns 200", status == 200, f"got {status} {body}")

    status, body = request(
        "POST",
        f"{API}/attendance/clock-out",
        {
            "organization_id": org_id,
            "latitude": 6.4478,
            "longitude": 3.4723,
            "device_id": f"device-{suffix}",
        },
        token=worker_token,
    )
    check("second clock-out returns 409", status == 409, f"got {status} {body}")

    status, body = request(
        "GET",
        f"{API}/organizations/{org_id}/attendance",
        token=admin_token,
    )
    check("admin sees attendance records", status == 200 and body["total"] >= 1, f"got {status} {body}")

    print("\n== face enrollment ==")
    status, body = request(
        "POST",
        f"{API}/members/{membership_id}/face",
        {"face_photo_url": "data:image/png;base64,iVBORw0KGgo="},
        token=worker_token,
    )
    check("worker enrolls own face", status == 200 and body["isFaceEnrolled"] is True,
          f"got {status} {body}")

    status, body = request(
        "POST",
        f"{API}/members/{membership_id}/reset-device",
        token=admin_token,
    )
    check("admin resets device binding", status == 200 and body["boundDeviceId"] == "",
          f"got {status} {body}")

    print("\n== organization settings ==")
    settings_payload = {
        **org_payload,
        "name": "Smoke Chapel Renamed",
        "branch": "Ikoyi",
        "city": "Ikoyi",
        "timezone": "Africa/Accra",
        "phone": "+2348099999999",
    }

    status, body = request(
        "PATCH",
        f"{API}/organizations/{org_id}",
        settings_payload,
        token=admin_token,
    )
    check(
        "settings update replaces identity and location",
        status == 200
        and body.get("churchName") == "Smoke Chapel Renamed"
        and body.get("city") == "Ikoyi"
        and body.get("timezone") == "Africa/Accra"
        and body.get("adminPhone") == "+2348099999999",
        f"got {status} {body}",
    )

    status, body = request(
        "PATCH",
        f"{API}/organizations/{org_id}",
        {**settings_payload, "country": "NGA"},
        token=admin_token,
    )
    check("invalid country on update is rejected", status == 400, f"got {status} {body}")

    status, body = request(
        "PATCH",
        f"{API}/organizations/{org_id}",
        {
            **settings_payload,
            "schedule": {
                "enable_multi_shift": False,
                "mode": "PER_DAY",
                "service_days": [0, 5],
                "per_day": {
                    "0": {"window_open": "08:00", "on_time_cutoff": "08:30"}
                },
            },
        },
        token=admin_token,
    )
    check("invalid schedule on update is rejected", status == 400, f"got {status} {body}")

    print("\n== shift mode ==")
    shift_code = f"SH{suffix[-5:]}"

    shift_admin_email = f"shiftadmin.{suffix}@presenti.test"
    status, body = register("field_admin", shift_admin_email)
    check("shift admin registers", status == 201, f"got {status} {body}")
    time.sleep(2)
    status, body = verify(shift_admin_email)
    check("shift admin verifies", status == 200, f"got {status} {body}")
    status, body = login(shift_admin_email)
    shift_admin_token = body.get("access_token") if status == 200 else ""

    status, shift_org = request(
        "POST",
        f"{API}/organizations",
        {
            **org_payload,
            "name": "Shift Chapel",
            "code": shift_code,
            "schedule": {
                "enable_multi_shift": True,
                "mode": "VARY_BY_DAY",
                "allow_late_check_in": True,
                "shifts": [
                    {
                        "id": "MAIN",
                        "name": "Main Service",
                        "enabled": True,
                        "open": "00:00",
                        "cutoff": "23:30",
                    },
                    {
                        "id": "NIGHT",
                        "name": "Night",
                        "enabled": False,
                        "open": "21:00",
                        "cutoff": "21:30",
                    },
                ],
                "per_day_shifts": {str(day): ["MAIN"] for day in range(7)},
            },
        },
        token=shift_admin_token,
    )
    check("VARY_BY_DAY organization is created", status == 201, f"got {status} {shift_org}")
    shift_org_id = shift_org.get("id") if isinstance(shift_org, dict) else None
    check(
        "service_days is derived from per_day_shifts",
        bool(shift_org.get("schedule", {}).get("service_days") == list(range(7))),
        f"got {shift_org.get('schedule', {}).get('service_days')!r}",
    )

    shift_email = f"shift.{suffix}@presenti.test"
    status, body = register("workforce_member", shift_email)
    check("shift worker registers", status == 201, f"got {status} {body}")
    time.sleep(2)
    status, body = verify(shift_email)
    check("shift worker verifies", status == 200, f"got {status} {body}")
    status, body = login(shift_email)
    shift_token = body.get("access_token") if status == 200 else ""

    status, shift_member = request(
        "POST",
        f"{API}/memberships/join",
        {"org_code": shift_code},
        token=shift_token,
    )
    check("shift worker joins", status == 201, f"got {status} {shift_member}")
    shift_member_id = shift_member.get("id") if isinstance(shift_member, dict) else None

    # Face verification is mandatory by default for every organization.
    status, shift_enroll_challenge = request(
        "POST", f"{API}/face/challenge", {"purpose": "enroll"}, token=shift_token
    )
    shift_enroll_challenge_id = (
        shift_enroll_challenge.get("challenge_id", "")
        if isinstance(shift_enroll_challenge, dict)
        else ""
    )
    status, body = multipart_request(
        "POST",
        f"{API}/face/enroll",
        {"challenge_id": shift_enroll_challenge_id},
        "video",
        "evidence.mp4",
        enroll_video,
        token=shift_token,
    )
    shift_enroll_job_id = body.get("job_id", "") if isinstance(body, dict) else ""
    status, shift_enroll_result = wait_for_job(shift_enroll_job_id, shift_token)
    check(
        "shift worker enrolls face",
        status == 200 and shift_enroll_result.get("status") == "verified" and shift_enroll_result.get("enrolled") is True,
        f"got {status} {shift_enroll_result}",
    )
    status, shift_challenge = request("POST", f"{API}/face/challenge", {}, token=shift_token)
    shift_challenge_id = (
        shift_challenge.get("challenge_id", "") if isinstance(shift_challenge, dict) else ""
    )
    shift_verify_video = video_for_challenge(shift_challenge, dummy_video)
    status, shift_verification = multipart_request(
        "POST",
        f"{API}/face/verify",
        {"challenge_id": shift_challenge_id},
        "video",
        "evidence.mp4",
        shift_verify_video,
        token=shift_token,
    )
    shift_verify_job_id = (
        shift_verification.get("job_id", "") if isinstance(shift_verification, dict) else ""
    )
    status, shift_verify_result = wait_for_job(shift_verify_job_id, shift_token)
    check(
        "shift worker verifies face",
        status == 200
        and shift_verify_result.get("status") == "verified"
        and shift_verify_result.get("verified") is True,
        f"got {status} {shift_verify_result}",
    )
    shift_face_verification_id = (
        shift_verify_result.get("verification_id", "")
        if isinstance(shift_verify_result, dict)
        else ""
    )

    def punch(punch_id, device, face_verification_id=None):
        payload = {
            "organization_id": shift_org_id,
            "client_punch_id": punch_id,
            "latitude": 6.4478,
            "longitude": 3.4723,
            "device_id": device,
        }
        if face_verification_id:
            payload["face_verification_id"] = face_verification_id
        return request(
            "POST",
            f"{API}/attendance/clock-in",
            payload,
            token=shift_token,
        )

    status, body = punch(f"no-shift-{suffix}", f"dev-shift-{suffix}")
    check("punch without a shift is rejected", status == 422, f"got {status} {body}")

    status, body = request(
        "PATCH",
        f"{API}/members/{shift_member_id}",
        {"assigned_shift_id": "MAIN"},
        token=shift_admin_token,
    )
    check("admin assigns a shift", status == 200 and body.get("assignedShiftId") == "MAIN",
          f"got {status} {body}")

    status, body = punch(
        f"main-{suffix}", f"dev-shift-{suffix}", shift_face_verification_id
    )
    check("punch inside the assigned shift is accepted", status == 201, f"got {status} {body}")

    status, body = request(
        "PATCH",
        f"{API}/members/{shift_member_id}",
        {"assigned_shift_id": "NIGHT"},
        token=shift_admin_token,
    )
    check("admin can reassign to a disabled shift", status == 200, f"got {status} {body}")

    status, body = punch(f"night-{suffix}", f"dev-shift-{suffix}")
    check("punch on a disabled shift is rejected", status == 422, f"got {status} {body}")

    status, body = request(
        "PATCH",
        f"{API}/members/{shift_member_id}",
        {"assigned_shift_id": "GHOST"},
        token=shift_admin_token,
    )
    check("unknown shift is rejected", status == 400, f"got {status} {body}")

    print("\n== auth edges ==")
    status, body = request("POST", f"{API}/refresh", {"refresh_token": admin_refresh})
    check(
        "refresh rotates tokens",
        status == 200
        and body.get("access_token")
        and body.get("refresh_token") != admin_refresh
        and body.get("token_type") == "Bearer"
        and body.get("expires_in") == 900,
        f"got {status} {body}",
    )

    status, body = request("POST", f"{API}/refresh", {"refresh_token": "nope"})
    check("invalid refresh token returns 401/403", status in (401, 403, 400), f"got {status} {body}")

    status, body = request("GET", f"{API}/users/me")
    check("missing token returns 401", status == 401, f"got {status} {body}")

    status, body = request("POST", f"{API}/auth/google", {"id_token": "bad"})
    check("google endpoint rejects a bad token", status in (401, 503), f"got {status} {body}")

    print()
    if failures:
        print(f"{len(failures)} FAILED: {', '.join(failures)}")
        return 1

    print("All checks passed.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
