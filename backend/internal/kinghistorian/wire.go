package kinghistorian

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type dictionary struct {
	Entries []entry `json:"keyValueList"`
}

type entry struct {
	Key   string         `json:"key"`
	Value map[string]any `json:"value"`
}

func dict(entries ...entry) dictionary {
	return dictionary{Entries: entries}
}

func field(key, kind string, value any) entry {
	return entry{Key: key, Value: map[string]any{kind: value}}
}

func integer(key string, value int) entry { return field(key, "int32Value", value) }
func str(key, value string) entry         { return field(key, "stringValue", value) }
func uint64Field(key, value string) entry {
	return field(key, "uint64Value", value)
}

func stringsField(key string, values ...string) entry {
	return field(key, "stringArrayValue", map[string][]string{"stringArray": values})
}

func idsField(key string, values ...string) entry {
	return field(key, "uint64ArrayValue", map[string][]string{"uint64Array": values})
}

func dictField(key string, value dictionary) entry {
	return field(key, "stringDictionaryValue", value)
}

func dictsField(key string, values ...dictionary) entry {
	return field(key, "stringDictionaryArrayValue", map[string][]dictionary{"keyValueList": values})
}

type wireTime struct {
	Year        int        `json:"year"`
	Month       time.Month `json:"month"`
	Day         int        `json:"day"`
	Hour        int        `json:"hour"`
	Minute      int        `json:"minute"`
	Second      int        `json:"second"`
	Millisecond int        `json:"millisecond"`
	Microsecond int        `json:"microsecond"`
}

func dateField(key string, date time.Time) entry {
	date = date.UTC()
	year, month, day := date.Date()
	hour, min, sec := date.Clock()
	return field(key, "dateTimeValue", wireTime{year, month, day, hour, min, sec, date.Nanosecond() / 1e6, 0})
}

type responseDictionary struct {
	Entries []struct {
		Key   string  `json:"key"`
		Value variant `json:"value"`
	} `json:"keyValueList"`
}

type variant map[string]json.RawMessage

func readDictionary(data json.RawMessage) (map[string]any, error) {
	var source responseDictionary
	if err := json.Unmarshal(data, &source); err != nil {
		return nil, err
	}
	if source.Entries == nil {
		return nil, fmt.Errorf("缺少 keyValueList")
	}
	fields := make(map[string]any, len(source.Entries))
	for _, item := range source.Entries {
		value, err := item.Value.decode()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", item.Key, err)
		}
		fields[strings.ToLower(item.Key)] = value
	}
	return fields, nil
}

func (v variant) decode() (any, error) {
	for kind, data := range v {
		switch kind {
		case "stringDictionaryValue":
			return readDictionary(data)
		case "stringDictionaryArrayValue":
			return readCollection(data, "keyValueList", readDictionary)
		case "dataSet":
			return readDataSet(data)
		case "dataSetArray":
			return readCollection(data, "dataSetList", readDataSet)
		case "valueArrayValue":
			return readCollection(data, "values", readVariant)
		case "valueArray2DValue":
			return readCollection(data, "arrays", func(row json.RawMessage) ([]any, error) {
				return readCollection(row, "values", readVariant)
			})
		case "int64Value", "uint64Value":
			value, err := readJSON(data)
			if n, ok := value.(json.Number); ok {
				return n.String(), err
			}
			return value, err
		case "dateTimeValue":
			return readDate(data)
		case "dateTimeArray":
			return readCollection(data, "dateTimeArray", readDate)
		case "jsonStringValue":
			var encoded string
			if err := json.Unmarshal(data, &encoded); err != nil {
				return nil, err
			}
			return readJSON([]byte(encoded))
		default:
			if name, ok := strings.CutSuffix(kind, "ArrayValue"); ok {
				var values map[string]json.RawMessage
				if err := json.Unmarshal(data, &values); err != nil {
					return nil, err
				}
				if value, found := values[name+"Array"]; found {
					return readJSON(value)
				}
			}
			return readJSON(data)
		}
	}
	return nil, nil
}

func readJSON(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	err := decoder.Decode(&value)
	return value, err
}

func readCollection[T any](data json.RawMessage, key string, decode func(json.RawMessage) (T, error)) ([]T, error) {
	var fields map[string][]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	list := fields[key]
	items := make([]T, 0, len(list))
	for _, raw := range list {
		item, err := decode(raw)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func readVariant(data json.RawMessage) (any, error) {
	var value variant
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	return value.decode()
}

func readDate(data json.RawMessage) (any, error) {
	var date wireTime
	if err := json.Unmarshal(data, &date); err != nil {
		return nil, err
	}
	if date.Year == 0 || date.Month == 0 || date.Day == 0 {
		return nil, nil
	}
	value := time.Date(date.Year, date.Month, date.Day, date.Hour, date.Minute, date.Second, date.Millisecond*1e6, time.UTC)
	return value.Format(time.RFC3339Nano), nil
}

type record = map[string]any

func readDataSet(data json.RawMessage) ([]record, error) {
	var table struct {
		Fields []string `json:"fieldNames"`
		Rows   []struct {
			Values []variant `json:"values"`
		} `json:"fieldValues"`
	}
	if err := json.Unmarshal(data, &table); err != nil {
		return nil, err
	}
	result := make([]record, 0, len(table.Rows))
	for _, row := range table.Rows {
		if len(row.Values) != len(table.Fields) {
			return nil, fmt.Errorf("结果集列数与数据不一致")
		}
		item := make(record, len(table.Fields))
		for i, name := range table.Fields {
			value, err := row.Values[i].decode()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			item[strings.ToLower(name)] = value
		}
		result = append(result, item)
	}
	return result, nil
}
