#!/usr/bin/env python3
"""End-to-end smoke test for the Presenti API.

Requires the API, worker, Postgres, Redis and Mailpit to be running.
Every user is created with a unique email so the script is re-runnable.
"""

import json
import re
import sys
import urllib.error
import urllib.request

API = "http://localhost:8000/api/v1"
MAILPIT = "http://localhost:8025/api/v1"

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

    print("\n== presence + attendance ==")
    punch = {
        "organization_id": org_id,
        "client_punch_id": f"punch-{suffix}",
        "latitude": 6.4478,
        "longitude": 3.4723,
        "device_id": f"device-{suffix}",
        "face_verified": True,
        "face_confidence": 0.97,
    }

    status, record = request("POST", f"{API}/attendance/clock-in", punch, token=worker_token)
    check("clock-in inside geofence returns 201", status == 201, f"got {status} {record}")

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

    def punch(punch_id, device):
        return request(
            "POST",
            f"{API}/attendance/clock-in",
            {
                "organization_id": shift_org_id,
                "client_punch_id": punch_id,
                "latitude": 6.4478,
                "longitude": 3.4723,
                "device_id": device,
            },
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

    status, body = punch(f"main-{suffix}", f"dev-shift-{suffix}")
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
