package location

import (
	"bytes"
	"fmt"
)

type wireField struct {
	number int
	wire   int
	value  []byte
	raw    []byte
}

func patchWLOC(body []byte, target Settings) ([]byte, int, error) {
	if len(body) < 10 {
		return nil, 0, fmt.Errorf("WLOC 响应过短")
	}

	for offset := 0; offset <= 96 && offset+10 <= len(body); offset++ {
		frameLength := int(body[offset+8])<<8 | int(body[offset+9])
		if frameLength == 0 || offset+10+frameLength > len(body) {
			continue
		}
		patched, count, err := patchMessage(body[offset+10:offset+10+frameLength], target)
		if err != nil || count == 0 || bytes.Equal(patched, body[offset+10:offset+10+frameLength]) || len(patched) > 0xffff {
			continue
		}
		result := make([]byte, 0, len(body)+len(patched)-frameLength)
		result = append(result, body[:offset+8]...)
		result = append(result, byte(len(patched)>>8), byte(len(patched)))
		result = append(result, patched...)
		result = append(result, body[offset+10+frameLength:]...)
		return result, count, nil
	}

	patched, count, err := patchMessage(body, target)
	if err != nil || count == 0 || bytes.Equal(patched, body) {
		return nil, 0, fmt.Errorf("未找到可修改的 WLOC 坐标")
	}
	return patched, count, nil
}

func patchMessage(input []byte, target Settings) ([]byte, int, error) {
	fields, err := parseFields(input)
	if err != nil {
		return nil, 0, err
	}

	hasLatitude, hasLongitude := false, false
	for _, field := range fields {
		hasLatitude = hasLatitude || field.number == 1 && field.wire == 0
		hasLongitude = hasLongitude || field.number == 2 && field.wire == 0
	}

	result := make([]byte, 0, len(input))
	count := 0
	if hasLatitude && hasLongitude {
		for _, field := range fields {
			switch {
			case field.number == 1 && field.wire == 0:
				result = append(result, encodeField(1, 0, encodeVarint(uint64(int64(target.Latitude*1e8))))...)
				count++
			case field.number == 2 && field.wire == 0:
				result = append(result, encodeField(2, 0, encodeVarint(uint64(int64(target.Longitude*1e8))))...)
				count++
			case field.number == 3 && field.wire == 0:
				result = append(result, encodeField(3, 0, encodeVarint(uint64(target.Accuracy)))...)
			default:
				result = append(result, field.raw...)
			}
		}
		return result, count / 2, nil
	}

	for _, field := range fields {
		if field.wire != 2 {
			result = append(result, field.raw...)
			continue
		}
		patched, patchedCount, err := patchMessage(field.value, target)
		if err != nil || patchedCount == 0 {
			result = append(result, field.raw...)
			continue
		}
		result = append(result, encodeField(field.number, 2, patched)...)
		count += patchedCount
	}
	return result, count, nil
}

func parseFields(input []byte) ([]wireField, error) {
	fields := make([]wireField, 0)
	for index := 0; index < len(input); {
		start := index
		key, next, err := readVarint(input, index)
		if err != nil {
			return nil, err
		}
		index = next
		field := wireField{number: int(key >> 3), wire: int(key & 7)}
		if field.number == 0 {
			return nil, fmt.Errorf("protobuf 字段号不能为 0")
		}
		switch field.wire {
		case 0:
			_, index, err = readVarint(input, index)
		case 1:
			index += 8
		case 2:
			var length uint64
			length, index, err = readVarint(input, index)
			if err == nil && length <= uint64(len(input)-index) {
				field.value = input[index : index+int(length)]
				index += int(length)
			} else if err == nil {
				err = fmt.Errorf("protobuf 长度超出响应范围")
			}
		case 5:
			index += 4
		default:
			return nil, fmt.Errorf("不支持的 protobuf wire type %d", field.wire)
		}
		if err != nil || index > len(input) {
			if err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("protobuf 字段截断")
		}
		field.raw = input[start:index]
		fields = append(fields, field)
	}
	return fields, nil
}

func readVarint(input []byte, index int) (uint64, int, error) {
	var value uint64
	for shift := uint(0); shift < 64; shift += 7 {
		if index >= len(input) {
			return 0, index, fmt.Errorf("protobuf varint 截断")
		}
		b := input[index]
		index++
		value |= uint64(b&0x7f) << shift
		if b&0x80 == 0 {
			return value, index, nil
		}
	}
	return 0, index, fmt.Errorf("protobuf varint 过长")
}

func encodeField(number, wire int, value []byte) []byte {
	result := encodeVarint(uint64(number<<3 | wire))
	if wire == 2 {
		result = append(result, encodeVarint(uint64(len(value)))...)
	}
	return append(result, value...)
}

func encodeVarint(value uint64) []byte {
	result := make([]byte, 0, 10)
	for value >= 0x80 {
		result = append(result, byte(value)|0x80)
		value >>= 7
	}
	return append(result, byte(value))
}
