import React, { useState, useRef, useEffect, useCallback } from "react";
import {
  View,
  Text,
  Modal,
  TouchableOpacity,
  StyleSheet,
  Animated,
  Easing,
  ActivityIndicator,
  Vibration,
  Image,
} from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { CameraView, useCameraPermissions } from "expo-camera";
import AsyncStorage from "@react-native-async-storage/async-storage";
import * as Speech from "expo-speech";
import { Ionicons } from "@expo/vector-icons";
import { RNMLKitFaceDetector } from "@infinitered/react-native-mlkit-face-detection";
import {
  verifyFaceEnrollment,
  verifyFaceMatch,
} from "../services/aiFaceVerificationService";
import { withTimeout } from "../utils/networkTimeout";
import { C, MONO, R, S, T, shadow, ui } from "../constants/premium";

export type FaceScannerMode = "enroll" | "verify";

const STORAGE_KEY_FACE_GUIDE_SEEN = "@presenti_face_guide_seen";
const MAX_FACE_ATTEMPTS = 4;
const IMG_FACE_CLEAR = require("../../assets/images/face-guide-clear.png");
const IMG_FACE_MASK = require("../../assets/images/face-guide-mask.png");
const IMG_FACE_GLASSES = require("../../assets/images/face-guide-glasses.png");

interface FaceScannerModalProps {
  visible: boolean;
  mode: FaceScannerMode;
  alwaysShowGuide?: boolean;
  referencePhotoUrl?: string;
  onSuccess: (capturedDataUri: string) => void;
  onCancel: () => void;
  onFallbackBiometric?: () => void;
}

type ScanState = "ready" | "aligned" | "analyzing" | "confirm" | "success" | "error";
type StepStatus = "pending" | "active" | "done" | "error";
type LivenessChallenge = "nod" | "turn";

export const FaceScannerModal: React.FC<FaceScannerModalProps> = ({
  visible,
  mode,
  alwaysShowGuide = false,
  referencePhotoUrl,
  onSuccess,
  onCancel,
  onFallbackBiometric,
}) => {
  const insets = useSafeAreaInsets();
  const [permission, requestPermission] = useCameraPermissions();
  const [scanState, setScanState] = useState<ScanState>("ready");
  const [showGuide, setShowGuide] = useState<boolean>(false);
  const [guideChecked, setGuideChecked] = useState<boolean>(false);
  const [capturedUri, setCapturedUri] = useState<string | null>(null);
  const [cameraReady, setCameraReady] = useState(false);
  const [isMuted, setIsMuted] = useState(false);
  const [livenessChallenge, setLivenessChallenge] = useState<LivenessChallenge>("nod");
  const [livenessProgress, setLivenessProgress] = useState(0);
  const [step1State, setStep1State] = useState<StepStatus>("pending");
  const [step2State, setStep2State] = useState<StepStatus>("pending");
  const [pictureSize, setPictureSize] = useState<string | undefined>(undefined);
  const [statusMessage, setStatusMessage] = useState(
    "Position your face inside the circle"
  );
  const [subMessage, setSubMessage] = useState(
    "Ensure good lighting and look directly at the camera"
  );

  const cameraRef = useRef<CameraView>(null);
  const detectorRef = useRef<RNMLKitFaceDetector | null>(null);
  const isMountedRef = useRef(true);
  const visibleRef = useRef(visible);
  visibleRef.current = visible;
  const isMutedRef = useRef(isMuted);
  isMutedRef.current = isMuted;
  const scanSessionIdRef = useRef(0);
  const livenessFailuresRef = useRef(0);
  const totalFailuresRef = useRef(0);
  const preserveSpeechOnCloseRef = useRef(false);
  const abortControllerRef = useRef<AbortController | null>(null);
  const errorResetTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const successTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const laserAnim = useRef(new Animated.Value(0)).current;
  const pulseAnim = useRef(new Animated.Value(1)).current;
  const nudgeAnim = useRef(new Animated.Value(0)).current;

  const speakPrompt = useCallback((text: string, interrupt = false) => {
    if (isMutedRef.current) return;
    try {
      if (interrupt) {
        Speech.stop();
      }
      Speech.speak(text, { language: "en-US", rate: 1.08, pitch: 1.0 });
    } catch {}
  }, []);

  const toggleMute = useCallback(() => {
    setIsMuted((prev) => {
      const next = !prev;
      if (next) {
        try {
          Speech.stop();
        } catch {}
      }
      return next;
    });
  }, []);

  const speakErrorReason = useCallback(
    (reason?: string) => {
      if (!reason) return;
      const lower = reason.toLowerCase();
      if (lower.includes("mask") || lower.includes("cover")) {
        speakPrompt("Remove mask", true);
      } else if (lower.includes("glass")) {
        speakPrompt("Remove glasses", true);
      } else if (lower.includes("light") || lower.includes("dark") || lower.includes("shadow")) {
        speakPrompt("Poor lighting", true);
      } else if (lower.includes("fit") || lower.includes("center") || lower.includes("far")) {
        speakPrompt("Center face", true);
      } else if (lower.includes("multiple")) {
        speakPrompt("One face only", true);
      } else if (lower.includes("eye")) {
        speakPrompt("Open eyes", true);
      } else if (lower.includes("liveness") || lower.includes("movement") || lower.includes("nod")) {
        speakPrompt("No movement detected", true);
      } else if (lower.includes("photo") || lower.includes("screen") || lower.includes("live face") || lower.includes("spoof")) {
        speakPrompt("Live face only", true);
      } else if (lower.includes("mismatch") || lower.includes("match")) {
        speakPrompt("Face mismatch", true);
      } else if (lower.includes("no face") || lower.includes("no single")) {
        speakPrompt("No face", true);
      } else if (lower.includes("time")) {
        speakPrompt("Connection timed out", true);
      } else {
        speakPrompt(reason, true);
      }
    },
    [speakPrompt]
  );

  const clearPendingTimersAndAbort = useCallback((preserveSpeech = false) => {
    scanSessionIdRef.current += 1;
    if (!preserveSpeech) {
      try {
        Speech.stop();
      } catch {}
    }
    if (abortControllerRef.current) {
      try {
        abortControllerRef.current.abort();
      } catch {}
      abortControllerRef.current = null;
    }
    if (errorResetTimerRef.current) {
      clearTimeout(errorResetTimerRef.current);
      errorResetTimerRef.current = null;
    }
    if (successTimerRef.current) {
      clearTimeout(successTimerRef.current);
      successTimerRef.current = null;
    }
  }, []);

  const handleCameraReady = useCallback(async () => {
    try {
      if (cameraRef.current) {
        const sizes = await cameraRef.current.getAvailablePictureSizesAsync();
        if (Array.isArray(sizes) && sizes.length > 0) {
          // Pick a compact 320p–640p resolution (~8-20KB JPEG, 4x fewer vision tokens)
          const parsed = sizes
            .map((raw) => {
              const parts = raw.split("x").map((n) => parseInt(n, 10));
              if (parts.length !== 2 || isNaN(parts[0]) || isNaN(parts[1])) return null;
              const maxDim = Math.max(parts[0], parts[1]);
              const minDim = Math.min(parts[0], parts[1]);
              return { raw, maxDim, minDim };
            })
            .filter((x): x is { raw: string; maxDim: number; minDim: number } => Boolean(x));

          const ideal = parsed
            .filter((s) => s.maxDim >= 480 && s.maxDim <= 640 && s.minDim >= 320)
            .sort((a, b) => a.maxDim - b.maxDim)[0];

          const fallbackMedium = parsed
            .filter((s) => s.maxDim >= 320 && s.maxDim <= 800)
            .sort((a, b) => a.maxDim - b.maxDim)[0];

          const fallbackSmall = parsed.sort((a, b) => a.maxDim - b.maxDim)[0];
          const chosen = ideal?.raw || fallbackMedium?.raw || fallbackSmall?.raw;
          if (chosen && isMountedRef.current) {
            setPictureSize(chosen);
          }
        }
      }
    } catch {
      // Ignore if device camera driver does not report picture sizes
    } finally {
      if (isMountedRef.current) {
        setCameraReady(true);
      }
    }
  }, []);

  useEffect(() => {
    isMountedRef.current = true;
    return () => {
      isMountedRef.current = false;
      clearPendingTimersAndAbort(preserveSpeechOnCloseRef.current);
    };
  }, [clearPendingTimersAndAbort]);

  // Pre-initialize ML Kit face detector and warm Android TTS engine on mount
  useEffect(() => {
    Speech.getAvailableVoicesAsync().catch(() => {});
    try {
      Speech.speak(" ", { volume: 0 });
    } catch {}
    if (!detectorRef.current) {
      try {
        detectorRef.current = new RNMLKitFaceDetector({
          performanceMode: "fast",
          landmarkMode: false,
          contourMode: false,
          classificationMode: true,
          minFaceSize: 0.15,
        });
      } catch {
        detectorRef.current = null;
      }
    }
  }, []);

  const resetToLiveCamera = useCallback(() => {
    clearPendingTimersAndAbort();
    livenessFailuresRef.current = 0;
    totalFailuresRef.current = 0;
    setCameraReady(false);
    setCapturedUri(null);
    setLivenessProgress(0);
    setStep1State("pending");
    setStep2State("pending");
    setScanState("ready");
    setStatusMessage("Position your face inside the circle");
    setSubMessage(
      mode === "enroll"
        ? "One-time setup: center your face in good lighting"
        : "Look directly into the frame to confirm attendance"
    );
  }, [mode, clearPendingTimersAndAbort]);

  const handleCloseModal = useCallback(() => {
    clearPendingTimersAndAbort();
    setScanState("ready");
    onCancel();
  }, [clearPendingTimersAndAbort, onCancel]);

  // Show error for 3 seconds, stop verification, and auto-close modal after 4 failed attempts
  const showErrorAndAutoReset = useCallback(
    (
      title: string,
      subtitle: string,
      vibrationPattern: number | number[] = 110,
      autoReset = true
    ) => {
      clearPendingTimersAndAbort();
      if (!isMountedRef.current || !visibleRef.current) return;

      totalFailuresRef.current += 1;
      const reachedMax = totalFailuresRef.current >= MAX_FACE_ATTEMPTS;

      setScanState("error");
      setStatusMessage(reachedMax ? "Too Many Failed Attempts" : title);
      setSubMessage(
        reachedMax
          ? `${title}: ${subtitle} — Scanner closed.`
          : `${subtitle} (Attempt ${totalFailuresRef.current}/${MAX_FACE_ATTEMPTS})`
      );
      try {
        Vibration.vibrate(vibrationPattern);
      } catch {}

      if (reachedMax) {
        preserveSpeechOnCloseRef.current = true;
        speakPrompt(`${title}. Too many attempts`, true);
        errorResetTimerRef.current = setTimeout(() => {
          if (!isMountedRef.current || !visibleRef.current) return;
          onCancel();
        }, 1600);
        return;
      }

      speakErrorReason(title);

      if (!autoReset) return;

      errorResetTimerRef.current = setTimeout(() => {
        if (!isMountedRef.current || !visibleRef.current) return;
        setLivenessProgress(0);
        setStep1State("pending");
        setStep2State("pending");
        setScanState("ready");
        setStatusMessage("Position your face inside the circle");
        setSubMessage(
          mode === "enroll"
            ? "Ready for new scan — center your face in good lighting"
            : "Ready for new scan — look directly into the frame"
        );
      }, 2800);
    },
    [clearPendingTimersAndAbort, mode, onCancel, speakPrompt]
  );

  // Reset state whenever modal opens or closes
  useEffect(() => {
    if (visible) {
      preserveSpeechOnCloseRef.current = false;
      setCameraReady(false);
      setGuideChecked(false);
      resetToLiveCamera();
      if (permission && !permission.granted && permission.canAskAgain) {
        requestPermission().catch(() => {});
      }

      if (alwaysShowGuide) {
        setShowGuide(true);
        setGuideChecked(true);
      } else if (mode === "enroll") {
        AsyncStorage.getItem(STORAGE_KEY_FACE_GUIDE_SEEN)
          .then((seen) => {
            if (!isMountedRef.current) return;
            setShowGuide(seen !== "1");
            setGuideChecked(true);
          })
          .catch(() => {
            if (!isMountedRef.current) return;
            setShowGuide(false);
            setGuideChecked(true);
          });
      } else {
        setShowGuide(false);
        setGuideChecked(true);
      }
    } else {
      setCameraReady(false);
      setShowGuide(false);
      setGuideChecked(false);
      clearPendingTimersAndAbort(preserveSpeechOnCloseRef.current);
      preserveSpeechOnCloseRef.current = false;
    }
  }, [visible, alwaysShowGuide, mode, resetToLiveCamera, clearPendingTimersAndAbort]);

  const handleDismissGuide = useCallback(() => {
    if (!alwaysShowGuide) {
      AsyncStorage.setItem(STORAGE_KEY_FACE_GUIDE_SEEN, "1").catch(() => {});
    }
    setCameraReady(false);
    setShowGuide(false);
  }, [alwaysShowGuide]);

  // Hands-free auto-start: begin guided scan immediately once camera is ready and guide is dismissed
  useEffect(() => {
    if (
      !visible ||
      !guideChecked ||
      showGuide ||
      !permission?.granted ||
      !cameraReady ||
      scanState !== "ready"
    ) {
      return;
    }
    const timer = setTimeout(() => {
      if (isMountedRef.current && visibleRef.current) {
        handleCaptureAndVerify();
      }
    }, 20);
    return () => clearTimeout(timer);
  }, [visible, guideChecked, showGuide, permission?.granted, cameraReady, scanState]);

  // Laser scan beam animation during analysis
  useEffect(() => {
    if (scanState === "analyzing") {
      laserAnim.setValue(0);
      const loop = Animated.loop(
        Animated.sequence([
          Animated.timing(laserAnim, {
            toValue: 1,
            duration: 900,
            easing: Easing.inOut(Easing.ease),
            useNativeDriver: true,
          }),
          Animated.timing(laserAnim, {
            toValue: 0,
            duration: 900,
            easing: Easing.inOut(Easing.ease),
            useNativeDriver: true,
          }),
        ])
      );
      loop.start();
      return () => loop.stop();
    }
  }, [scanState, laserAnim]);

  // Gentle animated directional cue while liveness step is active
  useEffect(() => {
    if (step1State === "active") {
      nudgeAnim.setValue(0);
      const loop = Animated.loop(
        Animated.sequence([
          Animated.timing(nudgeAnim, {
            toValue: 1,
            duration: 550,
            easing: Easing.inOut(Easing.ease),
            useNativeDriver: true,
          }),
          Animated.timing(nudgeAnim, {
            toValue: 0,
            duration: 550,
            easing: Easing.inOut(Easing.ease),
            useNativeDriver: true,
          }),
        ])
      );
      loop.start();
      return () => loop.stop();
    } else {
      nudgeAnim.setValue(0);
    }
  }, [step1State, nudgeAnim]);

  // Subtle breathing ring pulse while ready
  useEffect(() => {
    if (scanState === "ready") {
      const pulse = Animated.loop(
        Animated.sequence([
          Animated.timing(pulseAnim, {
            toValue: 1.03,
            duration: 1050,
            easing: Easing.inOut(Easing.ease),
            useNativeDriver: true,
          }),
          Animated.timing(pulseAnim, {
            toValue: 1,
            duration: 1050,
            easing: Easing.inOut(Easing.ease),
            useNativeDriver: true,
          }),
        ])
      );
      pulse.start();
      return () => pulse.stop();
    } else {
      pulseAnim.setValue(1);
    }
  }, [scanState, pulseAnim]);

  const handleCaptureAndVerify = async () => {
    if (
      !cameraRef.current ||
      scanState === "analyzing" ||
      scanState === "success" ||
      scanState === "confirm"
    ) {
      return;
    }

    clearPendingTimersAndAbort();
    const sessionId = scanSessionIdRef.current;
    const controller = new AbortController();
    abortControllerRef.current = controller;

    setLivenessProgress(0);
    setStep1State("active");
    setStep2State("pending");
    setScanState("analyzing");
    setStatusMessage("Checking frame...");
    setSubMessage("Make sure only your face is in the frame");

    try {
      const isDetectorReady = () => {
        const s = detectorRef.current?.status;
        return s === "ready" || s === "done";
      };

      // If detector previously errored, re-initialize it
      if (detectorRef.current?.status === "error") {
        await detectorRef.current.initialize().catch(() => {});
      }

      // Wait briefly only if ML Kit is still in initial modelLoading
      for (let w = 0; w < 10; w++) {
        if (isDetectorReady()) break;
        await new Promise((r) => setTimeout(r, 150));
        if (
          !isMountedRef.current ||
          !visibleRef.current ||
          scanSessionIdRef.current !== sessionId ||
          controller.signal.aborted
        ) {
          return;
        }
      }

      let baselineBase64: string | null = null;

      if (!isDetectorReady()) {
        // Never skip liveness on native if ML Kit hasn't finished warming up yet
        showErrorAndAutoReset(
          "Preparing Face Scanner",
          "Liveness detector is warming up — retrying...",
          40
        );
        return;
      }

      if (isDetectorReady()) {
        // FIRST CHECK: Ensure there are no multiple faces in the frame before starting liveness
        let minAngle: number | null = null;
        let maxAngle: number | null = null;
        let faceSeenAtMs: number | null = null;

        const challenge: LivenessChallenge = Math.random() < 0.5 ? "nod" : "turn";
        const challengePrompt =
          challenge === "nod" ? "Please nod your head" : "Turn your head slightly";
        const challengeSub =
          challenge === "nod"
            ? "Nod your head down or up once"
            : "Turn your head slightly left or right";
        const challengeReminder =
          challenge === "nod"
            ? "Nod your head down once"
            : "Turn your head slightly left or right";
        const challengeThreshold = challenge === "nod" ? 7 : 8;

        if (cameraRef.current) {
          const preFrame = await cameraRef.current.takePictureAsync({
            base64: false,
            quality: 0.14,
            shutterSound: false,
          });
          if (
            !isMountedRef.current ||
            !visibleRef.current ||
            scanSessionIdRef.current !== sessionId ||
            controller.signal.aborted
          ) {
            return;
          }
          if (preFrame?.uri) {
            const preDet = await detectorRef.current?.detectFaces(preFrame.uri);
            const preFaces = preDet?.faces || [];
            if (preFaces.length > 1) {
              setStep1State("error");
              showErrorAndAutoReset(
                "Multiple Faces Detected",
                "Only one face allowed in the frame.",
                [0, 100, 60, 100],
                true
              );
              return;
            }
            if (preFaces.length === 1) {
              const initAngle =
                challenge === "nod"
                  ? preFaces[0].headEulerAngleX
                  : preFaces[0].headEulerAngleY;
              if (typeof initAngle === "number") {
                minAngle = initAngle;
                maxAngle = initAngle;
                faceSeenAtMs = Date.now();
              }
            }
          }
        }

        setLivenessChallenge(challenge);
        setStatusMessage(challengePrompt);
        setSubMessage(challengeSub);
        speakPrompt(challengePrompt);
        try {
          Vibration.vibrate(45);
        } catch {}

        // Phase 1: Liveness FIRST — track pitch (nod) or yaw (turn) range
        let reminded = false;
        let livenessPassed = false;

        for (let attempt = 0; attempt < 30; attempt++) {
          if (
            !isMountedRef.current ||
            !visibleRef.current ||
            scanSessionIdRef.current !== sessionId ||
            controller.signal.aborted ||
            !cameraRef.current
          ) {
            return;
          }

          const checkFrame = await cameraRef.current.takePictureAsync({
            base64: false,
            quality: 0.14,
            shutterSound: false,
          });
          if (!checkFrame?.uri) {
            await new Promise((r) => setTimeout(r, 60));
            continue;
          }

          const nodDet = await detectorRef.current?.detectFaces(checkFrame.uri);
          const nodFaces = nodDet?.faces || [];

          if (nodFaces.length === 0) {
            setSubMessage("Position your face in the circle");
            await new Promise((r) => setTimeout(r, 60));
            continue;
          }
          if (nodFaces.length > 1) {
            setStep1State("error");
            showErrorAndAutoReset(
              "Multiple Faces Detected",
              "Only one face allowed in the frame.",
              [0, 100, 60, 100],
              true
            );
            return;
          }

          const curAngle =
            challenge === "nod"
              ? nodFaces[0].headEulerAngleX
              : nodFaces[0].headEulerAngleY;
          if (typeof curAngle !== "number") continue;

          if (minAngle === null || maxAngle === null) {
            minAngle = curAngle;
            maxAngle = curAngle;
            faceSeenAtMs = Date.now();
            setSubMessage(challengeSub);
          } else {
            if (curAngle < minAngle) minAngle = curAngle;
            if (curAngle > maxAngle) maxAngle = curAngle;

            const delta = maxAngle - minAngle;
            const pct = Math.min(100, Math.round((delta / challengeThreshold) * 100));
            setLivenessProgress(pct);

            if (delta >= challengeThreshold) {
              livenessPassed = true;
              livenessFailuresRef.current = 0;
              setLivenessProgress(100);
              setStep1State("done");
              setStep2State("active");
              setStatusMessage(
                mode === "enroll"
                  ? "Good! Hold still, registering..."
                  : "Good! Hold still, verifying..."
              );
              setSubMessage("Look straight at the camera");
              speakPrompt(
                mode === "enroll"
                  ? "Good. Hold still, registering"
                  : "Good. Hold still, verifying",
                true
              );
              try {
                Vibration.vibrate([0, 40, 40, 40]);
              } catch {}
              break;
            }

            if (faceSeenAtMs !== null) {
              const elapsed = Date.now() - faceSeenAtMs;
              if (!reminded && elapsed >= 2200) {
                reminded = true;
                setSubMessage(challengeReminder);
                speakPrompt(challengeReminder, true);
              } else if (elapsed >= 4800) {
                break;
              }
            }
          }
        }

        if (!livenessPassed) {
          livenessFailuresRef.current += 1;
          setStep1State("error");
          const shouldAutoRetry = livenessFailuresRef.current < 2;
          showErrorAndAutoReset(
            "Liveness Check Failed",
            shouldAutoRetry
              ? "No movement detected. Retrying shortly..."
              : "No movement detected. Tap Try Again when ready.",
            [0, 100, 60, 100],
            shouldAutoRetry
          );
          return;
        }

        // Brief settle so user looks straight back at the camera after nodding
        await new Promise((r) => setTimeout(r, 650));

        // Phase 2: Capture clean straight-on face with eyes open for enroll/verify
        for (let capAttempt = 0; capAttempt < 12; capAttempt++) {
          if (
            !isMountedRef.current ||
            !visibleRef.current ||
            scanSessionIdRef.current !== sessionId ||
            controller.signal.aborted ||
            !cameraRef.current
          ) {
            return;
          }

          const probe = await cameraRef.current.takePictureAsync({
            base64: true,
            quality: 0.42,
            shutterSound: false,
          });
          if (!probe?.uri || !probe?.base64) {
            await new Promise((r) => setTimeout(r, 150));
            continue;
          }

          const localDet = await detectorRef.current?.detectFaces(probe.uri);
          const faces = localDet?.faces || [];

          if (faces.length === 0) {
            setStatusMessage("Look straight at the camera");
            setSubMessage("Center your face inside the circle");
            await new Promise((r) => setTimeout(r, 160));
            continue;
          }
          if (faces.length > 1) {
            setStep2State("error");
            showErrorAndAutoReset(
              "Multiple Faces Detected",
              "Only one face allowed in the frame.",
              [0, 100, 60, 100],
              true
            );
            return;
          }

          const candidate = faces[0];
          const leftEye = candidate.leftEyeOpenProbability;
          const rightEye = candidate.rightEyeOpenProbability;
          if (
            candidate.hasLeftEyeOpenProbability &&
            candidate.hasRightEyeOpenProbability &&
            typeof leftEye === "number" &&
            typeof rightEye === "number" &&
            leftEye < 0.25 &&
            rightEye < 0.25
          ) {
            setStatusMessage("Open your eyes");
            setSubMessage("Look directly at the camera with eyes open");
            await new Promise((r) => setTimeout(r, 160));
            continue;
          }

          baselineBase64 = probe.base64;
          break;
        }

        if (!baselineBase64) {
          speakPrompt("No face detected", true);
          showErrorAndAutoReset(
            "No face detected",
            "Look straight at the camera in good light.",
            100
          );
          return;
        }
      } else {
        const photo = await cameraRef.current.takePictureAsync({
          base64: true,
          quality: 0.22,
          shutterSound: false,
        });
        if (!photo?.base64) {
          showErrorAndAutoReset(
            "Could not capture frame",
            "Hold steady and try again."
          );
          return;
        }
        baselineBase64 = photo.base64;
      }

      if (
        !isMountedRef.current ||
        !visibleRef.current ||
        scanSessionIdRef.current !== sessionId ||
        controller.signal.aborted
      ) {
        return;
      }

      setStatusMessage(
        mode === "enroll" ? "Registering face..." : "Verifying identity..."
      );
      setSubMessage(
        mode === "enroll"
          ? "Liveness confirmed — checking photo quality"
          : "Liveness confirmed — matching your face"
      );
      const dataUri = `data:image/jpeg;base64,${baselineBase64}`;

      if (mode === "enroll") {
        const res = await withTimeout(
          verifyFaceEnrollment(baselineBase64),
          22000,
          "Verification timed out. Check your internet connection."
        );
        if (
          !isMountedRef.current ||
          !visibleRef.current ||
          scanSessionIdRef.current !== sessionId
        ) {
          return;
        }

        if (res.valid) {
          totalFailuresRef.current = 0;
          setStep2State("done");
          setCapturedUri(dataUri);
          setScanState("confirm");
          setStatusMessage("Confirm Your Photo");
          setSubMessage("Make sure your face is clear, or retake below.");
          speakPrompt("Photo captured", true);
          Vibration.vibrate([0, 50, 40, 50]);
        } else {
          setStep2State("error");
          showErrorAndAutoReset(
            res.reason || "Face Not Clear",
            res.guidance,
            120
          );
        }
      } else {
        const res = await withTimeout(
          verifyFaceMatch(baselineBase64, referencePhotoUrl || ""),
          22000,
          "Verification timed out. Check your internet connection."
        );
        if (
          !isMountedRef.current ||
          !visibleRef.current ||
          scanSessionIdRef.current !== sessionId
        ) {
          return;
        }

        if (res.verified) {
          totalFailuresRef.current = 0;
          preserveSpeechOnCloseRef.current = true;
          setStep2State("done");
          setScanState("success");
          setStatusMessage("Biometric Identity Verified");
          setSubMessage(`Match confidence: ${Math.round(res.confidence)}%`);
          speakPrompt("Identity verified", true);
          Vibration.vibrate([0, 60, 40, 60]);
          successTimerRef.current = setTimeout(() => {
            if (
              !isMountedRef.current ||
              !visibleRef.current ||
              scanSessionIdRef.current !== sessionId
            ) {
              return;
            }
            onSuccess(dataUri);
          }, 550);
        } else {
          // Wrong face, obstruction, lighting, or spoof -> show the exact reason instead of generic "Verification Failed"
          setStep2State("error");
          const rawReason = (res.reason || "").trim();
          const lowerReason = rawReason.toLowerCase();
          let errorTitle = rawReason || (!res.isLivePerson ? "Live face only" : "Face mismatch");
          let errorSubtitle = rawReason || "Live face does not match the enrolled account owner.";

          if (lowerReason.includes("mask") || lowerReason.includes("cover")) {
            errorTitle = "Remove mask";
            errorSubtitle = "Take off your face mask and try again.";
          } else if (lowerReason.includes("glass")) {
            errorTitle = "Remove glasses";
            errorSubtitle = "Take off your glasses for a clear scan.";
          } else if (lowerReason.includes("light") || lowerReason.includes("dark") || lowerReason.includes("shadow")) {
            errorTitle = "Poor lighting";
            errorSubtitle = "Move to a brighter spot and look straight ahead.";
          } else if (!res.isLivePerson || lowerReason.includes("photo") || lowerReason.includes("screen") || lowerReason.includes("live")) {
            errorTitle = "Live face only";
            errorSubtitle = "No photos or screens — use your live face.";
          } else if (lowerReason.includes("confidence")) {
            errorTitle = "Face mismatch";
            errorSubtitle = rawReason;
          } else if (lowerReason.includes("mismatch") || lowerReason.includes("match") || lowerReason.includes("different")) {
            errorTitle = "Face mismatch";
            errorSubtitle = rawReason.includes(":")
              ? rawReason
              : "Live face does not match the enrolled account owner.";
          }

          showErrorAndAutoReset(
            errorTitle,
            errorSubtitle,
            [0, 100, 60, 100]
          );
        }
      }
    } catch (err: any) {
      if (
        !isMountedRef.current ||
        !visibleRef.current ||
        scanSessionIdRef.current !== sessionId ||
        controller.signal.aborted
      ) {
        return;
      }
      showErrorAndAutoReset(
        "Camera Scan Interrupted",
        err?.message || "Please center your face and try again."
      );
    }
  };

  const ringColor =
    scanState === "success" || scanState === "confirm" || scanState === "aligned"
      ? C.success
      : scanState === "error"
      ? C.danger
      : scanState === "analyzing"
      ? C.warn
      : C.accent;

  const statusBg =
    scanState === "success" || scanState === "confirm" || scanState === "aligned"
      ? C.successSoft
      : scanState === "error"
      ? C.dangerSoft
      : scanState === "analyzing"
      ? C.warnSoft
      : C.accentSoft;

  const laserTranslateY = laserAnim.interpolate({
    inputRange: [0, 1],
    outputRange: [20, 232],
  });

  return (
    <Modal
      visible={visible}
      animationType="fade"
      transparent={false}
      statusBarTranslucent
      onRequestClose={handleCloseModal}
    >
      <View
        style={[
          styles.container,
          {
            paddingTop: Math.max(insets.top, 20) + 10,
            paddingBottom: Math.max(insets.bottom, 16) + 12,
          },
        ]}
      >
        {/* Light Editorial Header */}
        <View style={styles.topBar}>
          <View style={{ flex: 1, paddingRight: 12 }}>
            <Text style={styles.topTag}>
              {mode === "enroll" ? "BIOMETRIC ENROLLMENT" : "PRESENCE VERIFICATION"}
            </Text>
            <Text style={styles.topTitle}>
              {mode === "enroll" ? "Register Your Face" : "Face Biometric Scan"}
            </Text>
          </View>
          <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
            <TouchableOpacity onPress={toggleMute} style={styles.closeBtn} activeOpacity={0.7}>
              <Ionicons
                name={isMuted ? "volume-mute" : "volume-high"}
                size={19}
                color={isMuted ? C.danger : C.ink}
              />
            </TouchableOpacity>
            <TouchableOpacity onPress={handleCloseModal} style={styles.closeBtn} activeOpacity={0.7}>
              <Ionicons name="close" size={20} color={C.ink} />
            </TouchableOpacity>
          </View>
        </View>

        {/* Pre-Scan Do & Don't Visual Guide (Mask & Glasses) */}
        {showGuide ? (
          <View style={styles.guideContainer}>
            <View style={styles.guideHeaderBox}>
              <Text style={styles.guideTitle}>Before You Scan</Text>
              <Text style={styles.guideSubtitle}>
                Keep your face uncovered and well-lit for fast verification.
              </Text>
            </View>

            {/* Row 1: Nose Mask Comparison */}
            <View style={styles.guideRowCard}>
              <View style={styles.guideSide}>
                <View style={[styles.guideFaceCircle, styles.guideFaceBad]}>
                  <Image source={IMG_FACE_MASK} style={styles.guideCartoonImg} resizeMode="cover" />
                  <View style={[styles.guideBadge, { backgroundColor: C.danger }]}>
                    <Ionicons name="close" size={12} color="#ffffff" />
                  </View>
                </View>
                <Text style={[styles.guideSideLabel, { color: C.danger }]}>No Nose Mask</Text>
              </View>

              <Ionicons name="arrow-forward" size={16} color={C.muted} />

              <View style={styles.guideSide}>
                <View style={[styles.guideFaceCircle, styles.guideFaceGood]}>
                  <Image source={IMG_FACE_CLEAR} style={styles.guideCartoonImg} resizeMode="cover" />
                  <View style={[styles.guideBadge, { backgroundColor: C.success }]}>
                    <Ionicons name="checkmark" size={12} color="#ffffff" />
                  </View>
                </View>
                <Text style={[styles.guideSideLabel, { color: C.success }]}>Clear Face</Text>
              </View>
            </View>

            {/* Row 2: Glasses Comparison */}
            <View style={styles.guideRowCard}>
              <View style={styles.guideSide}>
                <View style={[styles.guideFaceCircle, styles.guideFaceBad]}>
                  <Image source={IMG_FACE_GLASSES} style={styles.guideCartoonImg} resizeMode="cover" />
                  <View style={[styles.guideBadge, { backgroundColor: C.danger }]}>
                    <Ionicons name="close" size={12} color="#ffffff" />
                  </View>
                </View>
                <Text style={[styles.guideSideLabel, { color: C.danger }]}>No Glasses</Text>
              </View>

              <Ionicons name="arrow-forward" size={16} color={C.muted} />

              <View style={styles.guideSide}>
                <View style={[styles.guideFaceCircle, styles.guideFaceGood]}>
                  <Image source={IMG_FACE_CLEAR} style={styles.guideCartoonImg} resizeMode="cover" />
                  <View style={[styles.guideBadge, { backgroundColor: C.success }]}>
                    <Ionicons name="checkmark" size={12} color="#ffffff" />
                  </View>
                </View>
                <Text style={[styles.guideSideLabel, { color: C.success }]}>Uncovered Eyes</Text>
              </View>
            </View>

            <TouchableOpacity
              style={[styles.scanBtn, { marginTop: 8 }]}
              onPress={handleDismissGuide}
              activeOpacity={0.85}
            >
              <Ionicons name="scan-outline" size={20} color="#ffffff" />
              <Text style={styles.scanBtnText}>I'M READY — START SCAN</Text>
            </TouchableOpacity>
          </View>
        ) : (
        <>
        {/* Floating Guidance Card */}
        <View style={styles.guidanceCard}>
          <View style={[styles.guidanceDotWrap, { backgroundColor: statusBg }]}>
            <View style={[styles.guidanceDot, { backgroundColor: ringColor }]} />
          </View>
          <View style={{ flex: 1 }}>
            <Text style={[styles.guidanceTitle, { color: ringColor === C.accent ? C.ink : ringColor }]}>
              {statusMessage}
            </Text>
            <Text style={styles.guidanceSub}>{subMessage}</Text>
          </View>
        </View>

        {/* 2-Step Progress Pills */}
        <View style={styles.stepPillsRow}>
          <View
            style={[
              styles.stepPill,
              step1State === "done" && styles.stepPillDone,
              step1State === "active" && styles.stepPillActive,
              step1State === "error" && styles.stepPillError,
            ]}
          >
            <Ionicons
              name={
                step1State === "done"
                  ? "checkmark-circle"
                  : step1State === "error"
                  ? "close-circle"
                  : "body-outline"
              }
              size={14}
              color={
                step1State === "done"
                  ? C.success
                  : step1State === "error"
                  ? C.danger
                  : step1State === "active"
                  ? C.accent
                  : C.muted
              }
            />
            <Text
              style={[
                styles.stepPillText,
                step1State === "done" && { color: C.success },
                step1State === "active" && { color: C.accent },
                step1State === "error" && { color: C.danger },
              ]}
            >
              1. Liveness
            </Text>
          </View>

          <View
            style={[
              styles.stepPill,
              step2State === "done" && styles.stepPillDone,
              step2State === "active" && styles.stepPillActive,
              step2State === "error" && styles.stepPillError,
            ]}
          >
            {step2State === "active" ? (
              <ActivityIndicator size="small" color={C.accent} style={{ transform: [{ scale: 0.7 }] }} />
            ) : (
              <Ionicons
                name={
                  step2State === "done"
                    ? "checkmark-circle"
                    : step2State === "error"
                    ? "close-circle"
                    : "scan-outline"
                }
                size={14}
                color={
                  step2State === "done"
                    ? C.success
                    : step2State === "error"
                    ? C.danger
                    : C.muted
                }
              />
            )}
            <Text
              style={[
                styles.stepPillText,
                step2State === "done" && { color: C.success },
                step2State === "active" && { color: C.accent },
                step2State === "error" && { color: C.danger },
              ]}
            >
              {mode === "enroll" ? "2. Face Capture" : "2. Face Match"}
            </Text>
          </View>
        </View>

        {/* Animated Cartoon Head Guide (Nods or Turns live during Step 1) */}
        {step1State === "active" && scanState === "analyzing" && (
          <View style={styles.avatarGuideWrap}>
            <View style={styles.avatarCircle}>
              <Animated.Image
                source={IMG_FACE_CLEAR}
                style={[
                  styles.avatarCartoonImg,
                  {
                    transform:
                      livenessChallenge === "nod"
                        ? [
                            {
                              translateY: nudgeAnim.interpolate({
                                inputRange: [0, 1],
                                outputRange: [-3, 6],
                              }),
                            },
                            {
                              scaleY: nudgeAnim.interpolate({
                                inputRange: [0, 1],
                                outputRange: [1.02, 0.92],
                              }),
                            },
                          ]
                        : [
                            {
                              translateX: nudgeAnim.interpolate({
                                inputRange: [0, 1],
                                outputRange: [-6, 6],
                              }),
                            },
                            {
                              rotate: nudgeAnim.interpolate({
                                inputRange: [0, 1],
                                outputRange: ["-6deg", "6deg"],
                              }),
                            },
                          ],
                  },
                ]}
                resizeMode="cover"
              />
            </View>
            <View style={styles.avatarProgressCol}>
              <Text style={styles.avatarGuideLabel}>
                {livenessChallenge === "nod" ? "COPY: NOD HEAD" : "COPY: TURN SLIGHTLY"}
              </Text>
              <View style={styles.avatarBarRow}>
                <View style={styles.avatarBarTrack}>
                  <View
                    style={[
                      styles.livenessBarFill,
                      { width: `${Math.max(10, livenessProgress)}%` },
                    ]}
                  />
                </View>
                <Text style={styles.avatarPctText}>{livenessProgress}%</Text>
              </View>
            </View>
          </View>
        )}

        {/* Circular Floating Camera / Confirmation Portal */}
        <View style={styles.portalWrapper}>
          {!permission?.granted ? (
            <View style={styles.permissionBox}>
              <View style={ui.iconBubble}>
                <Ionicons name="camera-outline" size={24} color={C.accent} />
              </View>
              <Text style={styles.permissionTitle}>Camera Access Required</Text>
              <Text style={styles.permissionSub}>
                Presenti needs front camera access to verify your live facial identity.
              </Text>
              <TouchableOpacity
                style={styles.permissionBtn}
                onPress={requestPermission}
                activeOpacity={0.85}
              >
                <Text style={styles.permissionBtnText}>ALLOW CAMERA ACCESS</Text>
              </TouchableOpacity>
            </View>
          ) : (
            <View style={styles.portalGroup}>
              <Animated.View
                style={[
                  styles.outerRing,
                  {
                    borderColor: ringColor,
                    transform: [{ scale: pulseAnim }],
                  },
                ]}
              >
                <View style={styles.circleMask}>
                  {scanState === "confirm" && capturedUri ? (
                    <Image
                      source={{ uri: capturedUri }}
                      style={styles.camera}
                      resizeMode="cover"
                    />
                  ) : (
                    <CameraView
                      ref={cameraRef}
                      style={styles.camera}
                      facing="front"
                      pictureSize={pictureSize}
                      onCameraReady={handleCameraReady}
                    />
                  )}

                  {/* Dotted Face Alignment Oval */}
                  {scanState !== "success" && scanState !== "confirm" && scanState !== "error" && (
                    <View
                      style={[
                        styles.faceGuideOval,
                        scanState === "aligned" && styles.faceGuideOvalAligned,
                      ]}
                      pointerEvents="none"
                    />
                  )}

                  {/* Error Red X Overlay */}
                  {scanState === "error" && (
                    <View style={styles.errorOverlay}>
                      <View style={styles.errorCrossCircle}>
                        <Ionicons name="close" size={48} color="#ffffff" />
                      </View>
                    </View>
                  )}

                  {/* Success Checkmark Overlay */}
                  {scanState === "success" && (
                    <View style={styles.successOverlay}>
                      <View style={styles.successCheckCircle}>
                        <Ionicons name="checkmark" size={48} color="#ffffff" />
                      </View>
                    </View>
                  )}
                </View>
              </Animated.View>

              <View style={styles.securityPill}>
                <Ionicons name="shield-checkmark" size={13} color={C.accent} />
                <Text style={styles.securityPillText}>
                  {scanState === "confirm"
                    ? "PREVIEW & CONFIRM CAPTURE"
                    : "LIVENESS & ANTI-SPOOFING ACTIVE"}
                </Text>
              </View>
            </View>
          )}
        </View>

        {/* Bottom Action Dock */}
        <View style={styles.bottomActions}>
          {permission?.granted && scanState === "confirm" && capturedUri ? (
            <View style={{ gap: 10 }}>
              <TouchableOpacity
                style={[styles.scanBtn, { backgroundColor: C.success }]}
                onPress={() => onSuccess(capturedUri)}
                activeOpacity={0.85}
              >
                <Ionicons name="checkmark-circle" size={20} color="#ffffff" />
                <Text style={styles.scanBtnText}>USE THIS PHOTO</Text>
              </TouchableOpacity>

              <TouchableOpacity
                style={styles.retakeSecondaryBtn}
                onPress={resetToLiveCamera}
                activeOpacity={0.8}
              >
                <Ionicons name="refresh" size={18} color={C.ink} />
                <Text style={styles.retakeSecondaryBtnText}>RETAKE PHOTO</Text>
              </TouchableOpacity>
            </View>
          ) : (
            permission?.granted && (
              <TouchableOpacity
                style={[
                  styles.scanBtn,
                  scanState === "aligned" && { backgroundColor: C.success },
                  scanState === "analyzing" && styles.scanBtnDisabled,
                  scanState === "success" && { backgroundColor: C.success },
                ]}
                onPress={() => {
                  livenessFailuresRef.current = 0;
                  handleCaptureAndVerify();
                }}
                disabled={scanState === "analyzing" || scanState === "success"}
                activeOpacity={0.85}
              >
                {scanState === "analyzing" ? (
                  <ActivityIndicator size="small" color="#ffffff" />
                ) : (
                  <Ionicons
                    name={
                      scanState === "success"
                        ? "checkmark-circle"
                        : "scan-outline"
                    }
                    size={20}
                    color="#ffffff"
                  />
                )}
                <Text style={styles.scanBtnText}>
                  {scanState === "analyzing"
                    ? "VERIFYING FACE..."
                    : scanState === "success"
                    ? "VERIFIED"
                    : scanState === "error"
                    ? "TRY SCAN AGAIN"
                    : mode === "enroll"
                    ? "CAPTURE & ENROLL FACE"
                    : "SCAN FACE TO VERIFY"}
                </Text>
              </TouchableOpacity>
            )
          )}

          {onFallbackBiometric &&
            scanState !== "success" &&
            scanState !== "confirm" && (
              <TouchableOpacity
                style={styles.fallbackBtn}
                onPress={onFallbackBiometric}
                disabled={scanState === "analyzing"}
                activeOpacity={0.75}
              >
                <Ionicons
                  name="finger-print-outline"
                  size={16}
                  color={C.ink2}
                />
                <Text style={styles.fallbackBtnText}>
                  Use Device Biometric / PIN Instead
                </Text>
              </TouchableOpacity>
            )}
        </View>
        </>
        )}
      </View>
    </Modal>
  );
};

const styles = StyleSheet.create({
  container: {
    flex: 1,
    backgroundColor: C.canvas,
    paddingHorizontal: S.screenX,
    justifyContent: "space-between",
  },
  topBar: {
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "space-between",
    marginBottom: 10,
  },
  topTag: {
    ...T.labelSm,
    color: C.accent,
  },
  topTitle: {
    ...T.display,
    fontSize: 24,
    marginTop: 2,
  },
  closeBtn: {
    width: 40,
    height: 40,
    borderRadius: 20,
    backgroundColor: C.card,
    alignItems: "center",
    justifyContent: "center",
    ...shadow.card,
  },
  guidanceCard: {
    ...ui.card,
    flexDirection: "row",
    alignItems: "center",
    gap: 12,
    paddingVertical: 14,
    paddingHorizontal: S.md,
  },
  guidanceDotWrap: {
    width: 34,
    height: 34,
    borderRadius: 17,
    alignItems: "center",
    justifyContent: "center",
  },
  guidanceDot: {
    width: 10,
    height: 10,
    borderRadius: 5,
  },
  guidanceTitle: {
    ...T.heading,
    fontSize: 15,
  },
  guidanceSub: {
    ...T.caption,
    fontSize: 12.5,
    marginTop: 2,
  },
  stepPillsRow: {
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "center",
    gap: 10,
    marginTop: 10,
  },
  stepPill: {
    flexDirection: "row",
    alignItems: "center",
    gap: 6,
    paddingHorizontal: 12,
    paddingVertical: 6,
    borderRadius: 999,
    backgroundColor: C.card,
    borderWidth: 1,
    borderColor: "rgba(20, 39, 72, 0.12)",
  },
  stepPillActive: {
    borderColor: C.accent,
    backgroundColor: C.accentSoft,
  },
  stepPillDone: {
    borderColor: C.success,
    backgroundColor: C.successSoft,
  },
  stepPillError: {
    borderColor: C.danger,
    backgroundColor: C.dangerSoft,
  },
  stepPillText: {
    ...T.labelSm,
    fontSize: 11.5,
    color: C.muted,
  },
  livenessBarFill: {
    height: "100%",
    backgroundColor: C.success,
    borderRadius: 3,
  },
  avatarGuideWrap: {
    flexDirection: "row",
    alignItems: "center",
    alignSelf: "center",
    gap: 12,
    marginTop: 12,
    paddingHorizontal: 14,
    paddingVertical: 10,
    borderRadius: 16,
    backgroundColor: C.card,
    borderWidth: 1,
    borderColor: "rgba(45,129,255,0.22)",
    ...shadow.card,
  },
  avatarCircle: {
    width: 50,
    height: 50,
    borderRadius: 25,
    backgroundColor: "#DCFCE7",
    alignItems: "center",
    justifyContent: "center",
    overflow: "hidden",
    borderWidth: 1.5,
    borderColor: "rgba(45,129,255,0.28)",
  },
  avatarCartoonImg: {
    width: 52,
    height: 52,
  },
  guideCartoonImg: {
    width: 64,
    height: 64,
    borderRadius: 32,
  },
  avatarShoulders: {
    position: "absolute",
    bottom: -4,
    width: 32,
    height: 14,
    borderTopLeftRadius: 16,
    borderTopRightRadius: 16,
    backgroundColor: C.ink,
    opacity: 0.25,
  },
  avatarHead: {
    width: 24,
    height: 28,
    borderRadius: 12,
    backgroundColor: C.ink,
    alignItems: "center",
    justifyContent: "center",
  },
  avatarFaceFeatures: {
    alignItems: "center",
    gap: 4,
  },
  avatarEyesRow: {
    flexDirection: "row",
    gap: 5,
  },
  avatarEye: {
    width: 3.5,
    height: 3.5,
    borderRadius: 2,
    backgroundColor: "#ffffff",
  },
  avatarMouth: {
    width: 7,
    height: 2,
    borderRadius: 1,
    backgroundColor: "rgba(255,255,255,0.85)",
  },
  avatarProgressCol: {
    gap: 5,
  },
  avatarGuideLabel: {
    ...T.labelSm,
    fontSize: 11,
    color: C.ink,
  },
  avatarBarRow: {
    flexDirection: "row",
    alignItems: "center",
    gap: 8,
  },
  avatarBarTrack: {
    width: 92,
    height: 6,
    borderRadius: 3,
    backgroundColor: "rgba(20, 39, 72, 0.12)",
    overflow: "hidden",
  },
  avatarPctText: {
    fontFamily: MONO,
    fontSize: 11,
    fontWeight: "700",
    color: C.ink2,
  },
  guideContainer: {
    flex: 1,
    justifyContent: "center",
    gap: 14,
    paddingBottom: 16,
  },
  guideHeaderBox: {
    alignItems: "center",
    marginBottom: 4,
  },
  guideTitle: {
    ...T.heading,
    fontSize: 20,
    color: C.ink,
  },
  guideSubtitle: {
    ...T.caption,
    fontSize: 13,
    textAlign: "center",
    marginTop: 4,
    color: C.ink2,
  },
  guideRowCard: {
    ...ui.card,
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "space-around",
    paddingVertical: 16,
    paddingHorizontal: 14,
  },
  guideSide: {
    alignItems: "center",
    gap: 8,
    width: 112,
  },
  guideFaceCircle: {
    width: 64,
    height: 64,
    borderRadius: 32,
    alignItems: "center",
    justifyContent: "center",
    borderWidth: 2,
  },
  guideFaceBad: {
    backgroundColor: C.dangerSoft,
    borderColor: C.danger,
  },
  guideFaceGood: {
    backgroundColor: C.successSoft,
    borderColor: C.success,
  },
  guideHead: {
    width: 34,
    height: 40,
    borderRadius: 17,
    backgroundColor: C.ink,
    alignItems: "center",
    justifyContent: "center",
    gap: 5,
    overflow: "hidden",
  },
  guideMaskOverlay: {
    width: 28,
    height: 14,
    borderRadius: 5,
    backgroundColor: "#60a5fa",
    borderWidth: 1,
    borderColor: "#ffffff",
  },
  guideGlassesRow: {
    flexDirection: "row",
    alignItems: "center",
  },
  guideLens: {
    width: 10,
    height: 8,
    borderRadius: 3,
    borderWidth: 1.5,
    borderColor: "#ffffff",
    backgroundColor: "rgba(96, 165, 250, 0.45)",
  },
  guideBridge: {
    width: 4,
    height: 1.5,
    backgroundColor: "#ffffff",
  },
  guideBadge: {
    position: "absolute",
    right: -2,
    bottom: -2,
    width: 20,
    height: 20,
    borderRadius: 10,
    alignItems: "center",
    justifyContent: "center",
    borderWidth: 2,
    borderColor: "#ffffff",
  },
  guideSideLabel: {
    ...T.labelSm,
    fontSize: 11.5,
  },
  portalWrapper: {
    flex: 1,
    alignItems: "center",
    justifyContent: "center",
  },
  portalGroup: {
    alignItems: "center",
    gap: 18,
  },
  outerRing: {
    width: 316,
    height: 316,
    borderRadius: 158,
    borderWidth: 5,
    alignItems: "center",
    justifyContent: "center",
    backgroundColor: C.card,
    ...shadow.raised,
  },
  circleMask: {
    width: 296,
    height: 296,
    borderRadius: 148,
    overflow: "hidden",
    position: "relative",
    backgroundColor: "#0f172a",
  },
  camera: {
    width: "100%",
    height: "100%",
  },
  faceGuideOval: {
    position: "absolute",
    top: 22,
    left: 36,
    right: 36,
    bottom: 22,
    borderRadius: 120,
    borderWidth: 2,
    borderStyle: "dashed",
    borderColor: "rgba(255, 255, 255, 0.65)",
  },
  faceGuideOvalAligned: {
    borderColor: C.success,
    borderWidth: 2.5,
  },
  laserLine: {
    position: "absolute",
    left: 0,
    right: 0,
    height: 3,
    backgroundColor: C.accent,
    shadowColor: C.accent,
    shadowOffset: { width: 0, height: 0 },
    shadowOpacity: 1,
    shadowRadius: 8,
  },
  successOverlay: {
    position: "absolute",
    top: 0,
    left: 0,
    right: 0,
    bottom: 0,
    backgroundColor: "rgba(18, 161, 80, 0.35)",
    alignItems: "center",
    justifyContent: "center",
  },
  successCheckCircle: {
    width: 82,
    height: 82,
    borderRadius: 41,
    backgroundColor: C.success,
    alignItems: "center",
    justifyContent: "center",
  },
  errorOverlay: {
    position: "absolute",
    top: 0,
    left: 0,
    right: 0,
    bottom: 0,
    backgroundColor: "rgba(220, 38, 38, 0.35)",
    alignItems: "center",
    justifyContent: "center",
  },
  errorCrossCircle: {
    width: 82,
    height: 82,
    borderRadius: 41,
    backgroundColor: C.danger,
    alignItems: "center",
    justifyContent: "center",
  },
  securityPill: {
    ...ui.pill,
    backgroundColor: C.card,
    borderWidth: 1,
    borderColor: C.lineCard,
    paddingHorizontal: 14,
    paddingVertical: 7,
  },
  securityPillText: {
    ...T.labelSm,
    fontSize: 10,
    color: C.ink2,
  },
  permissionBox: {
    ...ui.card,
    padding: S.lg,
    alignItems: "center",
    gap: 10,
    maxWidth: 340,
  },
  permissionTitle: {
    ...T.title,
    fontSize: 17,
  },
  permissionSub: {
    ...T.caption,
    textAlign: "center",
  },
  permissionBtn: {
    ...ui.btnPrimary,
    marginTop: 8,
    width: "100%",
  },
  permissionBtnText: {
    ...ui.btnPrimaryText,
  },
  bottomActions: {
    gap: 10,
  },
  scanBtn: {
    ...ui.btnPrimary,
    ...shadow.raised,
  },
  scanBtnDisabled: {
    opacity: 0.75,
  },
  scanBtnText: {
    ...ui.btnPrimaryText,
  },
  retakeSecondaryBtn: {
    ...ui.btnSecondary,
  },
  retakeSecondaryBtnText: {
    ...ui.btnSecondaryText,
  },
  fallbackBtn: {
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "center",
    gap: 6,
    paddingVertical: 10,
  },
  fallbackBtnText: {
    ...T.caption,
    color: C.ink2,
    fontWeight: "600",
  },
});
